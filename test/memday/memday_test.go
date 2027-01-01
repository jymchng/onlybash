//go:build memday && linux

// Package memday measures what the daemon and the terminal app hold over a
// day's work (card #236): the real program on pseudo-terminals, a model
// server in this process, no network.
//
//	go test -tags memday -run TestMemoryOfADay -v -timeout 30m ./test/memday
//
// MEMDAY_TURNS (default 500) is the length of the long session,
// MEMDAY_SESSIONS (10) how many clients are open at the end, MEMDAY_LINES
// (40000, about 229 KB) what each command prints, MEMDAY_IDLE_SECONDS (60)
// the time an idle process is watched, and MEMDAY_OUT a folder that keeps
// the heap profiles. The run stops when its processes hold 1 GB together,
// and stops every process it started.
package memday

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jymchng/onlybash/internal/termtest"
)

const memoryLimit = 1 << 30

func number(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	return def
}

var turnRE = regexp.MustCompile(`turn-\d+-\d+`)

// modelServer answers each prompt with one bash call and then a text that
// ends with "end-of-" and the prompt's name.
func modelServer(lines int, requests *atomic.Int64) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"alpha"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		raw, _ := io.ReadAll(r.Body)
		var in struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
			Tools []json.RawMessage `json:"tools"`
		}
		_ = json.Unmarshal(raw, &in)
		n, name := len(in.Messages), ""
		for i := n - 1; i >= 0 && name == ""; i-- {
			if in.Messages[i].Role == "user" {
				if all := turnRE.FindAllString(string(in.Messages[i].Content), -1); len(all) > 0 {
					name = all[len(all)-1]
				}
			}
		}
		msg, finish := map[string]any{"role": "assistant"}, "stop"
		switch {
		case n == 0 || len(in.Tools) == 0 || bytes.Contains(in.Messages[n-1].Content, []byte("detailed summary of the conversation")):
			// A compaction; it may offer the tools too.
			msg["content"] = "A short summary of the work so far. The request is " + name
		case in.Messages[n-1].Role == "tool":
			msg["content"] = "## Result\n\n" + strings.Repeat("The command printed **many** lines and `all` of them were read.\n\n", 20) + "end-of-" + name
		default:
			finish = "tool_calls"
			msg["content"] = ""
			msg["tool_calls"] = []map[string]any{{
				"id": "call_" + name + "_" + strconv.FormatInt(requests.Load(), 10), "type": "function",
				"function": map[string]any{"name": "bash", "arguments": fmt.Sprintf(`{"command":"seq 1 %d","description":"Count for %s"}`, lines, name)},
			}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "c", "object": "chat.completion", "created": 1, "model": "alpha",
			"choices": []map[string]any{{"index": 0, "finish_reason": finish, "message": msg}},
			"usage":   map[string]any{"prompt_tokens": len(raw) / 4, "completion_tokens": 100, "total_tokens": len(raw)/4 + 100},
		})
	})
	return httptest.NewServer(mux)
}

type day struct {
	t        *testing.T
	dir, bin string
	env      []string
	args     []string
	line     []string // the command that runs another at the far end of a line
}

// pids are the live processes of this run, known by their environment.
func (d *day) pids() []int {
	var out []int
	all, _ := filepath.Glob("/proc/[0-9]*/environ")
	for _, p := range all {
		b, _ := os.ReadFile(p)
		if bytes.Contains(b, []byte("ONLYBASH_MEMDAY_DIR="+d.dir)) {
			n, _ := strconv.Atoi(strings.Split(p, "/")[2])
			out = append(out, n)
		}
	}
	return out
}

func (d *day) stopAll() {
	for range 20 {
		ps := d.pids()
		if len(ps) == 0 {
			return
		}
		for _, p := range ps {
			_ = syscall.Kill(p, syscall.SIGKILL)
		}
		time.Sleep(100 * time.Millisecond)
	}
	d.t.Errorf("still running: %v", d.pids())
}

func statusKB(pid int, key string) int {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, key+":") {
			n, _ := strconv.Atoi(strings.Fields(l)[1])
			return n
		}
	}
	return 0
}

// cpu is the processor time a process has used.
func cpu(pid int) time.Duration {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
	if len(f) < 13 {
		return 0
	}
	u, _ := strconv.Atoi(f[11])
	s, _ := strconv.Atoi(f[12])
	return time.Duration(u+s) * 10 * time.Millisecond
}

type heapNumbers struct{ Heap, Total, Mallocs, Goroutines uint64 }

// report prints a process's memory: RSS as it was, then the heap in use.
func (d *day) report(state, who string, pid int) {
	d.t.Helper()
	rss, peak := statusKB(pid, "VmRSS"), statusKB(pid, "VmHWM")
	h := d.heap(who, pid)
	fmt.Printf("%-22s %-9s heap %7.1f MB  rss %6.1f MB  peak %6.1f MB  allocated %8.1f MB  goroutines %d\n",
		state, who, float64(h.Heap)/1e6, float64(rss)/1e3, float64(peak)/1e3, float64(h.Total)/1e6, h.Goroutines)
	if out := os.Getenv("MEMDAY_OUT"); out != "" {
		base := filepath.Join(d.dir, strconv.Itoa(pid))
		for _, kind := range []string{".pprof", ".goroutines"} {
			if b, err := os.ReadFile(base + kind); err == nil {
				_ = os.WriteFile(filepath.Join(out, strings.ReplaceAll(state, " ", "-")+"-"+who+kind), b, 0o600)
			}
		}
	}
}

// heap collects a process's garbage and reads its numbers.
func (d *day) heap(who string, pid int) (h heapNumbers) {
	d.t.Helper()
	base := filepath.Join(d.dir, strconv.Itoa(pid))
	_ = os.Remove(base + ".json")
	if err := syscall.Kill(pid, syscall.SIGUSR1); err != nil {
		d.t.Fatalf("%s: %v", who, err)
	}
	for i := 0; ; i++ {
		if b, err := os.ReadFile(base + ".json"); err == nil && json.Unmarshal(b, &h) == nil {
			break
		}
		if i > 300 {
			d.t.Fatalf("%s wrote no heap numbers", who)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return h
}

type client struct {
	d    *day
	n    int
	pid  int
	tty  *os.File
	mu   sync.Mutex
	tail []byte
	sent int64     // bytes that came from it
	last time.Time // when the last of them did

	screen *termtest.Screen // what it shows, for see
	see    func(at time.Time)
}

func (d *day) start(n int) *client {
	d.t.Helper()
	person, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		d.t.Skip("no pseudo-terminal:", err)
	}
	fd := int(person.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		d.t.Fatal(err)
	}
	pts, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		d.t.Fatal(err)
	}
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 120}); err != nil {
		d.t.Fatal(err)
	}
	tty, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", pts), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		d.t.Fatal(err)
	}
	defer tty.Close()
	project := filepath.Join(d.dir, fmt.Sprintf("project-%d", n))
	if err := os.MkdirAll(project, 0o700); err != nil {
		d.t.Fatal(err)
	}
	cmd := exec.Command(d.bin, append(d.args, "--dangerously-skip-permissions")...)
	if len(d.line) > 0 {
		cmd = exec.Command(d.line[0], append(d.line[1:], "cd "+project+" && exec env "+strings.Join(d.env, " ")+" "+d.bin+" --dangerously-skip-permissions")...)
	}
	cmd.Dir, cmd.Env = project, d.env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		d.t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	d.t.Cleanup(func() { person.Close() })
	screen := termtest.New(d.t, 120, 40)
	screen.Wraps = true
	c := &client{d: d, n: n, pid: cmd.Process.Pid, tty: person, screen: screen}
	go func() {
		buf := make([]byte, 64<<10)
		for {
			k, err := person.Read(buf)
			if err != nil {
				return
			}
			c.mu.Lock()
			c.tail = append(c.tail, buf[:k]...)
			c.sent, c.last = c.sent+int64(k), time.Now()
			if c.screen != nil {
				_, _ = c.screen.Write(buf[:k])
			}
			if c.see != nil {
				c.see(c.last)
			}
			if len(c.tail) > 256<<10 {
				c.tail = append([]byte(nil), c.tail[len(c.tail)-128<<10:]...)
			}
			c.mu.Unlock()
		}
	}()
	c.wait("bypass", 60*time.Second)
	return c
}

func (c *client) wait(text string, limit time.Duration) {
	c.d.t.Helper()
	for start := time.Now(); time.Since(start) < limit; time.Sleep(20 * time.Millisecond) {
		c.mu.Lock()
		ok := bytes.Contains(c.tail, []byte(text))
		c.mu.Unlock()
		if ok {
			return
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.d.t.Fatalf("client %d never showed %q; it showed %q", c.n, text, c.tail[max(0, len(c.tail)-3000):])
}

// turns runs prompts from..to-1, one after the other.
func (c *client) turns(from, to int) {
	c.d.t.Helper()
	for i := from; i < to; i++ {
		name := fmt.Sprintf("turn-%d-%d", c.n, i)
		_, _ = c.tty.WriteString("do " + name)
		time.Sleep(50 * time.Millisecond)
		_, _ = c.tty.WriteString("\r")
		c.wait("end-of-"+name, 60*time.Second)
		time.Sleep(150 * time.Millisecond) // the turn's end follows its answer
	}
}

func (d *day) idle(state string, who map[string]int) {
	wait := time.Duration(number("MEMDAY_IDLE_SECONDS", 60)) * time.Second
	time.Sleep(6 * time.Second) // past the save that follows the last change
	before := map[string]time.Duration{}
	for n, p := range who {
		before[n] = cpu(p)
	}
	time.Sleep(wait)
	for n, p := range who {
		fmt.Printf("%-22s %-9s idle: %v of processor time in %v\n", state, n, cpu(p)-before[n], wait)
	}
}

func TestMemoryOfADay(t *testing.T) {
	dir := t.TempDir()
	d := &day{t: t, dir: dir, bin: filepath.Join(dir, "onlybash")}
	build := exec.Command("go", "build", "-tags", "memday", "-o", d.bin, "../../cmd/onlybash")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	var requests atomic.Int64
	srv := modelServer(number("MEMDAY_LINES", 40000), &requests)
	defer srv.Close()
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(filepath.Join(home, ".onlybash"), 0o700); err != nil {
		t.Fatal(err)
	}
	settings := fmt.Sprintf(`{"provider":"stub","model":"alpha","autoCompactTokens":60000,"providers":{"stub":{"title":"Stub","api":"openai","auth":"none","baseUrl":"%s/v1"}}}`, srv.URL)
	if err := os.WriteFile(filepath.Join(home, ".onlybash", "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	// A person's own environment: no memory limit from the caller.
	d.env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "ONLYBASH_HOME=" + filepath.Join(home, ".onlybash"),
		"TERM=xterm-256color", "LANG=C.UTF-8", "GOMAXPROCS=" + os.Getenv("GOMAXPROCS"),
		"OB_CAPPED=" + os.Getenv("OB_CAPPED"), "ONLYBASH_MEMDAY_DIR=" + dir,
	}
	defer d.stopAll()
	stop := make(chan struct{})
	defer close(stop)
	var most atomic.Int64
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(250 * time.Millisecond):
			}
			sum := int64(0)
			for _, p := range d.pids() {
				sum += int64(statusKB(p, "VmRSS")) << 10
			}
			most.Store(max(most.Load(), sum))
			if sum > memoryLimit {
				fmt.Printf("STOPPED: the processes hold %d MB\n", sum>>20)
				d.stopAll()
				return
			}
		}
	}()

	first := d.start(0)
	var lock struct{ PID int }
	b, err := os.ReadFile(filepath.Join(home, ".onlybash", "daemon.lock"))
	if err != nil {
		found, _ := filepath.Glob(filepath.Join(home, ".onlybash", "*"))
		t.Fatalf("%v; there is %v", err, found)
	}
	if err := json.Unmarshal(b, &lock); err != nil || lock.PID == 0 {
		t.Fatalf("daemon.lock %s: %v", b, err)
	}
	both := map[string]int{"daemon": lock.PID, "client": first.pid}
	state := func(name string) {
		for _, who := range []string{"daemon", "client"} {
			d.report(name, who, both[who])
		}
	}
	d.idle("new", both)
	state("new")
	turns := number("MEMDAY_TURNS", 500)
	first.turns(0, min(50, turns))
	state("50 turns")
	for at := 50; at < turns; {
		next := min(at-at%100+100, turns)
		first.turns(at, next)
		at = next
		state(fmt.Sprintf("%d turns", at))
	}
	d.idle("after the turns", both)

	sessions := number("MEMDAY_SESSIONS", 10)
	defer func() {
		fmt.Printf("model requests %d, most memory in all processes %d MB\n", requests.Load(), most.Load()>>20)
	}()
	if sessions == 1 {
		return
	}
	clients := []*client{first}
	for n := 1; n < sessions; n++ {
		c := d.start(n)
		c.turns(0, 5)
		clients = append(clients, c)
	}
	d.report("all sessions", "daemon", lock.PID)
	for _, c := range clients[1:] {
		d.report("all sessions", fmt.Sprintf("client-%d", c.n), c.pid)
	}
	all := map[string]int{"daemon": lock.PID}
	for _, c := range clients {
		all[fmt.Sprintf("client-%d", c.n)] = c.pid
	}
	d.idle("all sessions", all)
}
