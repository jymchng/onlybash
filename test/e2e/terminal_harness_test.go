//go:build e2e && linux

package e2e

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The tests in terminal_test.go walk through the real program in tmux. This
// file starts it, types, reads the screen, and leaves nothing running.

const (
	waitLimit = 20 * time.Second       // for a text to show on the screen
	pollEvery = 40 * time.Millisecond  // between two looks at the screen
	drawn     = 160 * time.Millisecond // a screen that stayed the same this long is drawn
)

// walkMark is in the environment of every process a walk starts, so that all
// of them can be found again.
const walkMark = "ONLYBASH_E2E_WALK"

// binaryDir holds the program the walks run, once it is built.
var binaryDir string

// buildOnlyBash builds the program once. ONLYBASH_E2E_BINARY names one that
// is built already.
var buildOnlyBash = sync.OnceValues(func() (string, error) {
	if exe := os.Getenv("ONLYBASH_E2E_BINARY"); exe != "" {
		return filepath.Abs(exe)
	}
	dir, err := os.MkdirTemp("", "ob-e2e-")
	if err != nil {
		return "", err
	}
	binaryDir = dir
	exe := filepath.Join(dir, "onlybash")
	cmd := exec.Command("go", "build", "-o", exe, "../../cmd/onlybash")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go build: %w\n%s", err, out)
	}
	return exe, nil
})

// openWalks are the walks to stop when the run is interrupted.
var openWalks struct {
	sync.Mutex
	list []*walk
}

func TestMain(m *testing.M) {
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-interrupted
		openWalks.Lock()
		for _, w := range openWalks.list {
			w.stop()
		}
		_ = os.RemoveAll(binaryDir)
		os.Exit(1)
	}()
	code := m.Run()
	_ = os.RemoveAll(binaryDir)
	os.Exit(code)
}

// walk is a home, a project folder that is no git checkout, a stand-in model
// and a tmux server, all of its own.
type walk struct {
	t       *testing.T
	id      string
	dir     string
	exe     string
	project string
	env     []string
	panes   int
	gone    []string        // terminals that may be closed by now
	said    bool            // a failure has told the screen and the log
	known   map[string]bool // words no line may break in two
}

// terminal is one window of a walk, with the program in it.
type terminal struct {
	*walk
	name string
	sent []string // what was typed and pressed, for the log of a failure
}

func newWalk(t *testing.T) *walk {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		if os.Getenv("ONLYBASH_TEST_REQUIRE_TMUX") != "" {
			t.Fatal("tmux is not installed, and ONLYBASH_TEST_REQUIRE_TMUX is set")
		}
		t.Skip("tmux is not installed: the walk through the real program is skipped")
	}
	exe, err := buildOnlyBash()
	if err != nil {
		t.Fatal(err)
	}
	// Not t.TempDir: tmux's socket is in it, and its path must be short.
	dir, err := os.MkdirTemp("", "ob-walk-")
	if err != nil {
		t.Fatal(err)
	}
	w := &walk{t: t, id: rand.Text(), dir: dir, exe: exe, project: filepath.Join(dir, "project"), known: map[string]bool{}}
	model := httptest.NewServer(http.HandlerFunc(standIn))
	openWalks.Lock()
	openWalks.list = append(openWalks.list, w)
	openWalks.Unlock()
	t.Cleanup(func() {
		if t.Failed() && !w.said {
			t.Log(w.seen())
		}
		left := w.stop()
		model.Close()
		openWalks.Lock()
		openWalks.list = slices.DeleteFunc(openWalks.list, func(o *walk) bool { return o == w })
		openWalks.Unlock()
		if len(left) > 0 {
			t.Errorf("still running after they were asked to stop, now killed:\n%s", strings.Join(left, "\n"))
		}
	})
	home := filepath.Join(dir, "home")
	w.env = []string{
		"PATH=" + os.Getenv("PATH"), "SHELL=/bin/sh", "TERM=xterm-256color", "LANG=C.UTF-8",
		"HOME=" + home, "ONLYBASH_HOME=" + filepath.Join(home, ".onlybash"), "TMUX_TMPDIR=" + dir,
		walkMark + "=" + w.id,
	}
	w.write(filepath.Join(home, ".onlybash", "settings.json"), `{"provider":"standin","providers":{"standin":`+
		`{"api":"openai","auth":"none","model":"standin-1","baseUrl":"`+model.URL+`/v1"}}}`)
	w.write(filepath.Join(w.project, "main.go"), "package main\n")
	return w
}

func (w *walk) mkdir(path string) {
	w.t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		w.t.Fatal(err)
	}
}

func (w *walk) write(path, text string) {
	w.t.Helper()
	w.mkdir(filepath.Dir(path))
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *walk) tmux(args ...string) (string, error) {
	cmd := exec.Command("tmux", append([]string{"-u", "-f", "/dev/null", "-L", "walk"}, args...)...)
	cmd.Env, cmd.Dir = w.env, w.project
	out, err := cmd.CombinedOutput()
	if err != nil {
		err = fmt.Errorf("tmux %s: %w: %s", args[0], err, bytes.TrimSpace(out))
	}
	return string(out), err
}

func (w *walk) mustTmux(args ...string) string {
	w.t.Helper()
	out, err := w.tmux(args...)
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

// open starts the program with args in a new terminal of this width and 30
// rows. When it ends, the screen shows "[exit CODE]".
func (w *walk) open(width int, args ...string) *terminal {
	w.t.Helper()
	w.panes++
	p := &terminal{walk: w, name: "t" + strconv.Itoa(w.panes)}
	w.mustTmux(append([]string{"new-session", "-d", "-s", p.name, "-x", strconv.Itoa(width), "-y", "30", "-c", w.project,
		"sh", "-c", `trap : INT; "$0" "$@"; echo "[exit $?]"; exec sleep 1000`, w.exe}, args...)...)
	return p
}

// processes are the ones of this walk that still run, as "PID command".
func (w *walk) processes() (found []string) {
	mark := []byte("\x00" + walkMark + "=" + w.id + "\x00")
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, dir := range dirs {
		env, _ := os.ReadFile(filepath.Join(dir, "environ"))
		if bytes.Contains(append([]byte{0}, env...), mark) {
			line, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
			found = append(found, filepath.Base(dir)+" "+string(bytes.ReplaceAll(line, []byte{0}, []byte(" "))))
		}
	}
	return found
}

// stop ends the terminals and the daemon, kills what does not end in five
// seconds, returns that, and removes the walk's folder.
func (w *walk) stop() (killed []string) {
	_, _ = w.tmux("kill-server") // fails when no terminal was opened
	signalAll := func(list []string, s syscall.Signal) {
		for _, p := range list {
			pid, _, _ := strings.Cut(p, " ")
			if n, err := strconv.Atoi(pid); err == nil {
				_ = syscall.Kill(n, s)
			}
		}
	}
	signalAll(w.processes(), syscall.SIGTERM)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && len(w.processes()) > 0; {
		time.Sleep(pollEvery)
	}
	killed = w.processes()
	for i := 0; i < 50 && len(w.processes()) > 0; i++ {
		signalAll(w.processes(), syscall.SIGKILL)
		time.Sleep(pollEvery)
	}
	_ = os.RemoveAll(w.dir)
	return killed
}

// screen is what the terminal shows, without the empty rows at the end.
func (p *terminal) screen() string {
	p.t.Helper()
	return strings.TrimRight(p.mustTmux("capture-pane", "-p", "-t", p.name), "\n ")
}

// unbroken is the screen with the lines whole that the terminal broke.
func (p *terminal) unbroken() string {
	p.t.Helper()
	return strings.TrimRight(p.mustTmux("capture-pane", "-p", "-J", "-t", p.name), "\n ")
}

// keys presses keys by their tmux names, such as "Enter", "PageUp" or "BTab".
func (p *terminal) keys(names ...string) {
	p.t.Helper()
	p.sent = append(p.sent, names...)
	p.mustTmux(append([]string{"send-keys", "-t", p.name}, names...)...)
}

// typed types text and waits until the prompt shows it: a key that comes
// right behind it would count as part of a paste.
func (p *terminal) typed(text string) {
	p.t.Helper()
	p.sent = append(p.sent, strconv.Quote(text))
	p.mustTmux("send-keys", "-t", p.name, "-l", "--", text)
	p.wait("❯ " + text)
}

// say sends a prompt.
func (p *terminal) say(text string) {
	p.t.Helper()
	p.typed(text)
	p.keys("Enter")
}

// oneLine is text with every run of spaces and line ends as one space, so
// that it reads the same at every width.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// wait waits until the screen shows all texts, wherever their lines break
// between words.
func (p *terminal) wait(texts ...string) {
	p.t.Helper()
	p.until(fmt.Sprintf("the screen never showed all of %q", texts), func(screen string) bool {
		screen = oneLine(screen)
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(screen, oneLine(text)) })
	})
}

// passing ends the notice of the effort level, which leaves by itself after six
// seconds: two screens are compared once it has gone.
const passing = " · /effort"

// waitGone waits until the screen no longer shows text.
func (p *terminal) waitGone(text string) {
	p.t.Helper()
	p.until("the screen still shows "+strconv.Quote(text), func(screen string) bool {
		return !strings.Contains(oneLine(screen), oneLine(text))
	})
}

// waitStill waits until the screen stops changing: the turn is over, with its
// last lines. A running turn's sign moves.
func (p *terminal) waitStill() {
	p.t.Helper()
	last, since := "", time.Now()
	p.until("the screen never stood still", func(screen string) bool {
		if screen != last {
			last, since = screen, time.Now()
		}
		return time.Since(since) > 2*time.Second
	})
}

// until waits for a screen that is right, or fails with the last one.
func (p *terminal) until(problem string, right func(screen string) bool) {
	p.t.Helper()
	for end := time.Now().Add(waitLimit); ; time.Sleep(pollEvery) {
		screen := p.screen()
		if right(screen) {
			return
		}
		if time.Now().After(end) {
			p.fail(problem, screen)
		}
	}
}

func (p *terminal) fail(problem, screen string) {
	p.t.Helper()
	size, _ := p.tmux("display-message", "-p", "-t", p.name, "#{pane_width} columns, #{pane_height} rows")
	p.said = true
	p.t.Fatalf("%s\n──── keys sent ────\n%s\n──── the last screen, %s ────\n%s\n%s",
		problem, strings.Join(p.sent, " "), strings.TrimSpace(size), screen, p.daemonLog())
}

// seen is what a failure that did not come from a terminal's own wait leaves
// out: every screen of the walk, and the daemon's log.
func (w *walk) seen() string {
	var b strings.Builder
	names, err := w.tmux("list-sessions", "-F", "#{session_name}")
	if err != nil {
		fmt.Fprintf(&b, "──── no terminal: %v\n", err)
	}
	for _, name := range strings.Fields(names) {
		screen, err := w.tmux("capture-pane", "-p", "-t", name)
		if err != nil {
			screen = err.Error()
		}
		fmt.Fprintf(&b, "──── the screen of terminal %s ────\n%s\n", name, strings.TrimRight(screen, "\n"))
	}
	return b.String() + w.daemonLog()
}

func (w *walk) daemonLog() string {
	log, err := os.ReadFile(filepath.Join(w.dir, "home", ".onlybash", "daemon.log"))
	if err != nil {
		return "──── no daemon's log: " + err.Error()
	}
	return "──── end of the daemon's log ────\n" + string(log[max(0, len(log)-4000):])
}

// settled returns the screen once it stopped changing.
func (p *terminal) settled() string {
	p.t.Helper()
	last, since := p.screen(), time.Now()
	for end := time.Now().Add(waitLimit); time.Since(since) < drawn; time.Sleep(pollEvery) {
		if now := p.screen(); now != last {
			last, since = now, time.Now()
		}
		if time.Now().After(end) {
			p.fail("the screen never came to rest", last)
		}
	}
	return last
}

// resize gives the terminal another width and waits until all texts show
// again. Give one that is longer than a row: until the program has drawn the
// new size, its end is cut off.
func (p *terminal) resize(width int, texts ...string) {
	p.t.Helper()
	p.sent = append(p.sent, fmt.Sprintf("[%d columns]", width))
	p.mustTmux("resize-window", "-t", p.name, "-x", strconv.Itoa(width), "-y", "30")
	p.wait(texts...)
}

// learn remembers the words of a text, for wholeWords.
func (w *walk) learn(text string) {
	for _, word := range strings.Fields(text) {
		w.known[word] = true
	}
}

// wholeWords fails when a line on the screen breaks inside a word: one the
// terminal had to break itself, or one that was learned.
func (p *terminal) wholeWords() {
	p.t.Helper()
	screen := p.settled()
	joined := map[string]bool{} // the words when tmux joins the lines it broke
	for _, word := range strings.Fields(p.unbroken()) {
		joined[word] = true
	}
	for _, words := range []map[string]bool{joined, p.known} {
		if broken := brokenWords(screen, words); len(broken) > 0 {
			p.fail("a line breaks inside a word: "+strings.Join(broken, ", "), screen)
		}
	}
}

// brokenWords finds the words that are cut in two by the end of a row.
func brokenWords(screen string, words map[string]bool) (broken []string) {
	var end string // the last word of the row above
	for row := range strings.Lines(screen) {
		fields := strings.Fields(row)
		if len(fields) == 0 {
			end = ""
			continue
		}
		start := fields[0]
		if end != "" && words[end+start] && (!words[end] || !words[start]) {
			broken = append(broken, end+"|"+start)
		}
		end = fields[len(fields)-1]
	}
	return broken
}

// prose is the stand-in's answer to "tell a story": longer than three rows
// of 100 columns.
const prose = "The lighthouse keeper counted seventeen fishing boats before breakfast, " +
	"although yesterday's thunderstorm had scattered everything between the harbour and the northern islands. " +
	"Afterwards she repaired the enormous lantern, photographed several extraordinary clouds, " +
	"and telephoned her granddaughter about Wednesday's celebration."

var reminder = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)

// standIn is a model that speaks OpenAI's chat completions. The prompt picks
// the answer: "run: COMMAND" calls bash, "ask: QUESTION" asks whether red or
// blue and says the answer back, "count to N" answers in N lines, "plan: LINE" asks about a plan of 40 lines,
// "agents N" starts N subagents that take a minute each,
// "look at this" says how many pictures came with it, "tell a story" with prose, "slow N" with a word each tenth of a second;
// anything else is said back, also a message of "onlybash msg" that a turn at work reads.
func standIn(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		_, _ = io.WriteString(rw, `{"object":"list","data":[{"id":"standin-1","object":"model"}]}`)
		return
	}
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools  []json.RawMessage `json:"tools"`
		Stream bool              `json:"stream"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
		http.Error(rw, "no messages", http.StatusBadRequest)
		return
	}
	last := req.Messages[len(req.Messages)-1]
	var text string
	var pictures int
	if json.Unmarshal(last.Content, &text) != nil {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		_ = json.Unmarshal(last.Content, &parts)
		for _, part := range parts {
			text += part.Text
			if part.Type == "image_url" {
				pictures++
			}
		}
	}
	text = reminder.ReplaceAllString(text, "") // plan mode's stands before the prompt
	text, _, _ = strings.Cut(text, "<system-reminder>")
	text = strings.TrimSpace(text)

	message, finish := map[string]any{"role": "assistant"}, "stop"
	command, isCommand := strings.CutPrefix(text, "run: ")
	question, isQuestion := strings.CutPrefix(text, "ask: ")
	call := func(tool string, arguments any) {
		data, _ := json.Marshal(arguments)
		finish = "tool_calls"
		message["tool_calls"] = []any{map[string]any{"index": 0, "id": "call_" + strconv.Itoa(len(req.Messages)), "type": "function",
			"function": map[string]string{"name": tool, "arguments": string(data)}}}
	}
	var lines, agents int
	_, _ = fmt.Sscanf(text, "agents %d", &agents)
	switch _, _ = fmt.Sscanf(text, "count to %d", &lines); {
	case strings.Contains(text, `"call_to_judge"`): // auto mode's judge
		message["content"] = `{"decision":"allow"}`
	case strings.Contains(text, "<cross-session-message"): // alone, or in a notice when a turn was at work
		message["content"] = "You said: " + text
	case strings.Contains(text, "<task-notification>"):
		message["content"] = "An agent is done."
	case last.Role == "tool" && strings.Contains(text, "User has answered"):
		message["content"] = "You chose red."
		if strings.Contains(text, "Blue") {
			message["content"] = "You chose blue."
		}
	case last.Role == "tool":
		message["content"] = "The command is done."
	case isCommand && len(req.Tools) > 0:
		call("bash", map[string]string{"command": command})
	case strings.HasPrefix(text, "last: ") && len(req.Tools) > 0: // a command, and in the same answer the result that ends the turn
		call("bash", map[string]string{"command": strings.TrimPrefix(text, "last: ")})
		first := message["tool_calls"].([]any)
		call("structured_output", map[string]string{"color": "red"})
		second := message["tool_calls"].([]any)[0].(map[string]any)
		second["index"], second["id"] = 1, "call_last"
		message["tool_calls"] = append(first, second)
	case isQuestion && len(req.Tools) > 0:
		call("ask_user_question", map[string]any{"questions": []any{map[string]any{"question": question, "header": "Color", "multiSelect": false,
			"options": []any{map[string]string{"label": "Red", "description": "warm"}, map[string]string{"label": "Blue", "description": "cool"}}}}})
	case agents > 0 && len(req.Tools) > 0:
		finish = "tool_calls"
		var calls []any
		for i := range agents {
			data, _ := json.Marshal(map[string]string{"agent_id": fmt.Sprintf("helper-%d", i+1), "input": "slow 600"})
			calls = append(calls, map[string]any{"index": i, "id": fmt.Sprintf("call_%d_%d", len(req.Messages), i), "type": "function",
				"function": map[string]string{"name": "task", "arguments": string(data)}})
		}
		message["tool_calls"] = calls
	case strings.HasPrefix(text, "plan: ") && len(req.Tools) > 0:
		call("exit_plan_mode", map[string]string{"plan": "# Plan\n\n" + strings.Repeat("- "+strings.TrimPrefix(text, "plan: ")+"\n", 40)})
	case lines > 0:
		var b strings.Builder
		for i := range lines {
			fmt.Fprintf(&b, "This is line %d.\n", i+1)
		}
		message["content"] = b.String()
	case strings.HasPrefix(text, "look at this"):
		message["content"] = fmt.Sprintf("I see %d of them.", pictures)
	case text == "tell a story":
		message["content"] = prose
	default:
		message["content"] = "You said: " + text
	}
	usage := map[string]int{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}
	if !req.Stream {
		_ = json.NewEncoder(rw).Encode(map[string]any{"id": "x", "object": "chat.completion", "model": "standin-1", "usage": usage,
			"choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": finish}}})
		return
	}
	rw.Header().Set("Content-Type", "text/event-stream")
	send := func(choice map[string]any) {
		chunk, _ := json.Marshal(map[string]any{"id": "x", "object": "chat.completion.chunk", "model": "standin-1", "usage": usage, "choices": []any{choice}})
		_, _ = fmt.Fprintf(rw, "data: %s\n\n", chunk)
		_ = http.NewResponseController(rw).Flush()
	}
	var words int
	if _, _ = fmt.Sscanf(text, "slow %d", &words); words > 0 {
		message["content"] = ""
		for i := range words {
			send(map[string]any{"index": 0, "delta": map[string]any{"content": fmt.Sprintf("word%d ", i+1)}})
			select {
			case <-r.Context().Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	for _, choice := range []map[string]any{{"index": 0, "delta": message}, {"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
		send(choice)
	}
	_, _ = io.WriteString(rw, "data: [DONE]\n\n")
}
