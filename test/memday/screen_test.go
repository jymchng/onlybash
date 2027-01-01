//go:build memday && linux

package memday

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestTerminalOfADay watches the terminal app alone over a long conversation
// (card #513): what it holds and uses at rest and while an answer comes, how
// long keys take, and how many bytes it draws with.
//
//	go test -tags memday -run TestTerminalOfADay -v -timeout 40m ./test/memday
//
// SCREEN_TURNS (default "100,500") are the lengths at which it measures; a
// turn is ten messages. ONLYBASH_MEMDAY_BINARY names a program built with
// this tag, and SCREEN_THEN others that then continue the conversation.
func TestTerminalOfADay(t *testing.T) {
	d := newScreenDay(t)
	defer d.stopAll()
	c := d.start(0)
	c.wait("bypass", 30*time.Second)
	c.measure("new")
	at := 0
	for _, f := range strings.Split(or(os.Getenv("SCREEN_TURNS"), "100,500"), ",") {
		n, err := strconv.Atoi(f)
		if err != nil {
			t.Fatal(err)
		}
		c.turns(at, n)
		at = n
		c.measure(strconv.Itoa(n*10) + " messages")
	}
	// Other programs continue the same conversation, to be compared.
	d.args = []string{"-c"}
	for i, bin := range strings.Fields(os.Getenv("SCREEN_THEN")) {
		_ = syscall.Kill(c.pid, syscall.SIGTERM)
		time.Sleep(3 * time.Second)
		d.bin = bin
		begin := time.Now()
		c = d.start(0)
		c.wait("end-of-stream", 60*time.Second)
		fmt.Printf("continued by %s after %s ms\n", filepath.Base(bin), ms(time.Since(begin)))
		c.measure("continued " + strconv.Itoa(i+1))
	}
}

func newScreenDay(t *testing.T) *day {
	t.Helper()
	dir := t.TempDir()
	d := &day{t: t, dir: dir, bin: os.Getenv("ONLYBASH_MEMDAY_BINARY")}
	if d.bin == "" {
		d.bin = filepath.Join(dir, "onlybash")
		if out, err := exec.Command("go", "build", "-tags", "memday", "-o", d.bin, "../../cmd/onlybash").CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, out)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(longDay))
	t.Cleanup(srv.Close)
	home := filepath.Join(dir, "home")
	project := filepath.Join(dir, "project-0")
	for _, p := range []string{filepath.Join(home, ".onlybash"), project} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	settings := fmt.Sprintf(`{"provider":"stub","model":"alpha","autoCompactTokens":60000,"providers":{"stub":{"title":"Stub","api":"openai","auth":"none","baseUrl":"%s/v1"}}}`, srv.URL)
	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewGray(image.Rect(0, 0, 200, 100)))
	for name, data := range map[string][]byte{filepath.Join(home, ".onlybash", "settings.json"): []byte(settings), filepath.Join(project, "a.png"): pic.Bytes()} {
		if err := os.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d.env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "ONLYBASH_HOME=" + filepath.Join(home, ".onlybash"),
		"TERM=xterm-256color", "LANG=C.UTF-8", "GOMAXPROCS=" + os.Getenv("GOMAXPROCS"),
		"OB_CAPPED=" + os.Getenv("OB_CAPPED"), "ONLYBASH_MEMDAY_DIR=" + dir,
	}
	return d
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// longDay is a model whose turns have four calls (a long output, a new file,
// an edit, a picture) and an answer with a table; "stream" writes a word each
// tenth of a second.
func longDay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"alpha"}]}`)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var in struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools  []json.RawMessage `json:"tools"`
		Stream bool              `json:"stream"`
	}
	_ = json.Unmarshal(raw, &in)
	name, after := "", 0
	for i := len(in.Messages) - 1; i >= 0 && name == ""; i-- {
		switch m := in.Messages[i]; m.Role {
		case "tool":
			after++
		case "user":
			if all := turnRE.FindAllString(string(m.Content), -1); len(all) > 0 {
				name = all[len(all)-1]
			}
		}
	}
	call := func(tool string, args any) map[string]any {
		a, _ := json.Marshal(args)
		return map[string]any{"role": "assistant", "content": "", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("call_%s_%d", name, after), "type": "function",
			"function": map[string]any{"name": tool, "arguments": string(a)}}}}
	}
	msg, finish, words := map[string]any(nil), "tool_calls", 0
	last := ""
	if n := len(in.Messages); n > 0 {
		last = string(in.Messages[n-1].Content)
	}
	switch {
	case strings.Contains(last, "stream-please"):
		words = 100
	case strings.Contains(last, "twenty-please"):
		var calls []any
		for i := range 20 {
			a, _ := json.Marshal(map[string]string{"agent_id": fmt.Sprintf("helper %d", i), "input": fmt.Sprintf("stream-please, number %d", i)})
			calls = append(calls, map[string]any{"index": i, "id": fmt.Sprintf("call_helper_%d", i), "type": "function", "function": map[string]any{"name": "task", "arguments": string(a)}})
		}
		msg = map[string]any{"role": "assistant", "content": "", "tool_calls": calls}
	case strings.Contains(last, "background-please"):
		msg = call("bash", map[string]any{"command": "while sleep 5; do date; done", "description": "Watch", "run_in_background": true})
	case len(in.Tools) == 0 || strings.Contains(last, "detailed summary of the conversation") || after >= 4:
		finish = "stop"
		msg = map[string]any{"role": "assistant", "content": "## Result\n\n| File | Lines | Said |\n| --- | --- | --- |\n" +
			strings.Repeat("| internal/some/file.go | 120 | the **quick** brown fox `jumps` over |\n", 6) +
			"\n" + strings.Repeat("The command printed many lines and all of them were read. ", 6) + "\n\n```go\nfunc main() { println(\"hello\") }\n```\n\nend-of-" + name}
	case after == 0:
		msg = call("bash", map[string]string{"command": "seq -f 'a line of the output with the number %g' 1 400", "description": "Count"})
	case after == 1:
		msg = call("write", map[string]string{"path": "f.txt", "content": strings.Repeat(name+" one line of a file\n", 60)})
	case after == 2:
		msg = call("edit", map[string]string{"path": "f.txt", "old_string": strings.Repeat(name+" one line of a file\n", 60), "new_string": strings.Repeat("another line of "+name+"\n", 40)})
	default:
		msg = call("read", map[string]string{"path": "a.png"})
	}
	usage := map[string]int{"prompt_tokens": len(raw) / 4, "completion_tokens": 100, "total_tokens": len(raw)/4 + 100}
	if !in.Stream {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "c", "object": "chat.completion", "created": 1, "model": "alpha", "usage": usage,
			"choices": []any{map[string]any{"index": 0, "finish_reason": finish, "message": msg}}})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(delta map[string]any, finish any) {
		b, _ := json.Marshal(map[string]any{"id": "c", "object": "chat.completion.chunk", "created": 1, "model": "alpha", "usage": usage,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		w.(http.Flusher).Flush()
	}
	if words > 0 {
		for i := range words {
			send(map[string]any{"content": fmt.Sprintf("word%d and ", i)}, nil)
			time.Sleep(100 * time.Millisecond)
		}
		send(map[string]any{"content": "end-of-stream"}, nil)
		finish = "stop"
	} else {
		send(msg, nil)
	}
	send(map[string]any{}, finish)
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

// after types keys, waits until nothing more is drawn for a while, and says
// when the first and last bytes came and how many.
func (c *client) after(keys string, still time.Duration) (first, all time.Duration, sent int64) {
	c.mu.Lock()
	from := c.sent
	c.mu.Unlock()
	begin := time.Now()
	_, _ = c.tty.WriteString(keys)
	for {
		time.Sleep(time.Millisecond)
		c.mu.Lock()
		now, last := c.sent, c.last
		c.mu.Unlock()
		if first == 0 && now > from {
			first = time.Since(begin)
		}
		if time.Since(begin) > 15*time.Second || now > from && time.Since(last) > still || now == from && time.Since(begin) > still+2*time.Second {
			return first, max(0, last.Sub(begin)), now - from
		}
	}
}

func ms(d time.Duration) string { return fmt.Sprintf("%.0f", float64(d.Microseconds())/1000) }

func (c *client) many(state, what string, keys ...string) {
	var firsts []time.Duration
	var sum int64
	before := cpu(c.pid)
	for _, k := range keys {
		f, _, n := c.after(k, 60*time.Millisecond)
		firsts, sum = append(firsts, f), sum+n
	}
	slices.Sort(firsts)
	used := cpu(c.pid) - before
	fmt.Printf("%-15s %-22s median %4s ms  slowest %5s ms  %6d bytes each  cpu %.1f ms each\n", state, what,
		ms(firsts[len(firsts)/2]), ms(firsts[len(firsts)-1]), sum/int64(len(keys)), float64(used.Microseconds())/1000/float64(len(keys)))
}

func (c *client) rest(state, what string, long time.Duration) {
	c.mu.Lock()
	from := c.sent
	c.mu.Unlock()
	before := cpu(c.pid)
	time.Sleep(long)
	c.mu.Lock()
	n := c.sent - from
	c.mu.Unlock()
	fmt.Printf("%-15s %-22s cpu %5.0f ms a minute  %6d bytes a minute\n", state, what, float64((cpu(c.pid)-before).Milliseconds())*60/long.Seconds(), int64(float64(n)*60/long.Seconds()))
}

func (c *client) size(rows, cols uint16) {
	c.mu.Lock()
	c.screen = nil // it keeps its size
	c.mu.Unlock()
	_ = unix.IoctlSetWinsize(int(c.tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: rows, Col: cols})
}

func (c *client) once(state, what, keys string, still time.Duration) {
	before := cpu(c.pid)
	f, all, n := c.after(keys, still)
	fmt.Printf("%-15s %-22s first %5s ms  whole %5s ms  %6d bytes  cpu %d ms\n", state, what, ms(f), ms(all), n, (cpu(c.pid) - before).Milliseconds())
}

func (c *client) measure(state string) {
	wait := time.Duration(number("MEMDAY_IDLE_SECONDS", 30)) * time.Second
	time.Sleep(6 * time.Second)
	c.d.report(state, "client", c.pid)
	c.rest(state, "at rest", wait)
	c.many(state, "a key", strings.Split("abcdefghijklmnopqrst", "")...)
	c.many(state, "backspace", strings.Split(strings.Repeat("\x7f", 20), "")...)
	c.many(state, "page up", slices.Repeat([]string{"\x1b[5~"}, 20)...)
	c.once(state, "to the end", "\x1b[1;5F", 300*time.Millisecond)
	c.size(40, 80)
	c.once(state, "120 to 80 columns", "", 700*time.Millisecond)
	c.size(40, 120)
	c.once(state, "80 to 120 columns", "", 700*time.Millisecond)
	c.once(state, "transcript open", "\x0f", 500*time.Millisecond)
	c.many(state, "transcript page up", slices.Repeat([]string{"\x1b[5~"}, 10)...)
	c.once(state, "transcript close", "\x0f", 500*time.Millisecond)
	for _, command := range []string{"/rewind", "/resume", "/search"} {
		c.after(command, 200*time.Millisecond)
		if command == "/search" {
			c.after(" brown", 200*time.Millisecond)
		}
		c.once(state, command, "\r", 700*time.Millisecond)
		c.after("\x1b", 300*time.Millisecond)
		c.after("\x1b", 300*time.Millisecond)
		time.Sleep(600 * time.Millisecond)
		c.after("\x15", 200*time.Millisecond)
	}
	c.after("stream-please", 100*time.Millisecond)
	before := cpu(c.pid)
	c.mu.Lock()
	from := c.sent
	c.tail = nil
	c.mu.Unlock()
	_, _ = c.tty.WriteString("\r")
	time.Sleep(10 * time.Second) // an earlier answer may be on the screen
	c.wait("end-of-stream", 60*time.Second)
	c.mu.Lock()
	n := c.sent - from
	c.mu.Unlock()
	fmt.Printf("%-15s %-22s cpu %d ms in 10 s  %d bytes, 100 words\n", state, "an answer comes", (cpu(c.pid) - before).Milliseconds(), n)
	time.Sleep(time.Second)
}

// TestTerminalOverASlowLine is what a person far away gets: SCREEN_LINE is
// the command that has the slow line in it, as "ssh -tt -p 22 host". See
// evidence/card-513 for the container with 200 ms and 10 KB/s.
func TestTerminalOverASlowLine(t *testing.T) {
	line := strings.Fields(os.Getenv("SCREEN_LINE"))
	if len(line) == 0 {
		t.Skip("SCREEN_LINE is not set")
	}
	d := newScreenDay(t)
	d.line = line
	defer d.stopAll()
	c := d.start(0)
	time.Sleep(3 * time.Second)
	c.turns(0, 3)
	time.Sleep(8 * time.Second)
	still := 700 * time.Millisecond
	key := func(what string, keys ...string) {
		var firsts, alls []time.Duration
		var sum int64
		for _, k := range keys {
			f, all, n := c.after(k, still)
			firsts, alls, sum = append(firsts, f), append(alls, all), sum+n
		}
		slices.Sort(firsts)
		slices.Sort(alls)
		fmt.Printf("%-22s first median %5s ms  whole median %5s ms  slowest %5s ms  %6d bytes each\n", what,
			ms(firsts[len(firsts)/2]), ms(alls[len(alls)/2]), ms(alls[len(alls)-1]), sum/int64(len(keys)))
	}
	key("a key", strings.Split("abcdefghij", "")...)
	key("page up", slices.Repeat([]string{"\x1b[5~"}, 5)...)
	key("to the end", "\x1b[1;5F")
	key("wheel up", slices.Repeat([]string{"\x1b[<64;10;10M"}, 5)...)
	key("to the end", "\x1b[1;5F")
	key("transcript open", "\x0f")
	key("transcript close", "\x0f")
	c.after("\x15stream-please", still)
	c.mu.Lock()
	from := c.sent
	c.tail = nil
	c.mu.Unlock()
	begin := time.Now()
	_, _ = c.tty.WriteString("\r")
	time.Sleep(5 * time.Second)
	c.wait("end-of-stream", 90*time.Second)
	c.mu.Lock()
	n := c.sent - from
	c.mu.Unlock()
	fmt.Printf("%-22s whole after %.1f s, of which the model takes 10  %d bytes\n", "an answer comes", time.Since(begin).Seconds(), n)
}

// TestTerminalAtRest is what the terminal app uses while nobody types: alone,
// with a background shell, and with the agents' screen open on 50 sessions.
func TestTerminalAtRest(t *testing.T) {
	d := newScreenDay(t)
	defer d.stopAll()
	c := d.start(0)
	wait := time.Duration(number("MEMDAY_IDLE_SECONDS", 60)) * time.Second
	time.Sleep(6 * time.Second)
	c.rest("at rest", "alone", wait)
	c.after("background-please", 100*time.Millisecond)
	c.after("\r", 3*time.Second)
	time.Sleep(5 * time.Second)
	c.rest("at rest", "a background shell", wait)
	for i := range 50 {
		cmd := exec.Command(d.bin, "--bg", "-n", fmt.Sprintf("session %d", i), fmt.Sprintf("a question turn-9-%d", i))
		cmd.Dir, cmd.Env = filepath.Join(d.dir, "project-0"), d.env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	time.Sleep(60 * time.Second) // they come to their end
	c.rest("at rest", "50 sessions, hub shut", wait)
	c.after("\x1b[D", 3*time.Second)
	c.wait("session 4", 10*time.Second)
	c.many("at rest", "a key in the hub", slices.Repeat([]string{"\x1b[B"}, 20)...)
	time.Sleep(5 * time.Second)
	c.rest("at rest", "50 sessions, hub open", wait)
	c.d.report("at rest", "client", c.pid)
}
