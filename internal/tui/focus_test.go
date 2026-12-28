package tui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

func callEvents(id, name string, args map[string]any, summary string) []*core.Event {
	return []*core.Event{
		{Type: "tool.start", Data: map[string]any{"tool_call_id": id, "tool": name, "command": args["command"], "arguments": args}},
		{Type: "tool.end", Data: map[string]any{"tool_call_id": id, "tool": name, "summary": summary, "is_error": strings.HasPrefix(summary, "Error")}},
	}
}

// focusRun is a conversation of two prompts, of which the second calls tools.
func focusRun(t *testing.T, o Options) *model {
	t.Helper()
	m := newModel(o)
	m.width, m.height = 100, 40
	for i, prompt := range []string{"the first prompt", "the second prompt"} {
		m.addPrompt(prompt)
		m.startTurn()
		m.running = true
		if i == 1 {
			m.addAnswer("I look first.")
			for _, ev := range append(append(callEvents("c1", "bash", map[string]any{"command": "make"}, "built it"),
				callEvents("c2", "edit", map[string]any{"path": "a.txt", "old_string": "a\nb\nc", "new_string": "a\nB\nB2\nc"}, "Updated a.txt")...),
				callEvents("c3", "edit", map[string]any{"path": "b.txt", "old_string": "x", "new_string": "y"}, "Error: no such text")...) {
				next, _ := m.handleEvent(ev)
				m = *next
			}
		}
		m.answer = ""
		m.addAnswer([]string{"the first answer", "the second answer\n\n- with a list"}[i])
		m.finishTurn(nil, nil, nil)
	}
	return &m
}

func TestFocusView(t *testing.T) {
	for _, plain := range []bool{true, false} {
		o := plainOpts()
		o.Plain = plain
		o.HistoryFile = filepath.Join(t.TempDir(), "sub", "history.jsonl")
		m := focusRun(t, o)
		all := stripANSI(m.View())
		m.execCommandArgs("/focus", "")
		v := stripANSI(m.View())
		for _, want := range []string{"❯ the second prompt", "● Edited 2 files, ran 1 shell command · 1 failed +2 -1", "the second answer", "- with a list", "Focus view on"} {
			if !strings.Contains(v, want) {
				t.Errorf("plain %v: %q is missing:\n%s", plain, want, v)
			}
		}
		for _, not := range []string{"the first", "I look first", "Bash(", "built it", "Updated a.txt", "Thought for", "✻"} {
			if strings.Contains(v, not) {
				t.Errorf("plain %v: %q is shown:\n%s", plain, not, v)
			}
		}
		// What a command says is under the answer, and is no prompt.
		m.sessionReply("/rename", "It has a name now.", false)
		if v = stripANSI(m.View()); !strings.Contains(v, "the second answer") || !strings.Contains(v, "It has a name now.") {
			t.Errorf("plain %v: after a command:\n%s", plain, v)
		}
		m.history = m.history[:len(m.history)-2]
		// Ctrl+O shows everything meanwhile.
		m.openTranscript()
		if !strings.Contains(stripANSI(strings.Join(m.displayLines(), "\n")), "the first answer") {
			t.Errorf("plain %v: ctrl+o leaves something out", plain)
		}
		m.transcript = nil
		// The next conversation starts in it.
		if next := newModel(o); !next.focused() {
			t.Errorf("plain %v: not kept", plain)
		}
		m.execCommandArgs("/focus", "")
		m.toast = ""
		if v = stripANSI(m.View()); v != all {
			t.Errorf("plain %v: not as before:\n%s\n--- before\n%s", plain, v, all)
		}
		if next := newModel(o); next.focused() {
			t.Errorf("plain %v: still on", plain)
		}
	}
}

// While a turn works, the line counts what it did so far, and a prompt nobody
// typed goes on with the last one.
func TestFocusViewWhileATurnRuns(t *testing.T) {
	o := plainOpts()
	o.Screen = &config.Settings{ViewMode: "focus"}
	m := focusRun(t, o)
	m.autoTurn = true
	m.startTurn()
	m.running = true
	for _, ev := range callEvents("c9", "bash", map[string]any{"command": "make test"}, "ok") {
		m, _ = m.handleEvent(ev)
	}
	m.addAnswer("still writing")
	v := m.View()
	if !strings.Contains(v, "ran 2 shell commands") || !strings.Contains(v, "still writing") || !strings.Contains(v, "❯ the second prompt") || strings.Contains(v, "the second answer") {
		t.Fatalf("%s", v)
	}
	// A new width and scrolling keep to what is shown.
	m.height = 12
	m.scroll = 2
	next, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	if v := next.View(); strings.Contains(v, "the first") {
		t.Fatalf("%s", v)
	}
}

// The file snapshots know what shell commands changed.
func TestFocusViewCountsWhatTheFilesSay(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"prompts":[{"n":1,"insertions":99},{"n":2,"insertions":7,"deletions":4}]}`))
	}))
	defer srv.Close()
	o := plainOpts()
	o.Screen = &config.Settings{ViewMode: "focus"}
	m := focusRun(t, o)
	m.opts.Client, m.sessionID = client.New(srv.URL), "ses_1"
	ask := m.askFocusDiff()
	if ask == nil || m.askFocusDiff() != nil {
		t.Fatal("not asked once")
	}
	next, _ := m.Update(ask())
	if v := next.View(); !strings.Contains(v, "1 failed +7 -4") {
		t.Fatalf("%s", v)
	}
	*m = next.(model)
	m.startTurn()
	if m.metrics.focus.diff.added != 0 {
		t.Fatal("counts for the next prompt too")
	}
}

func TestFocusViewOfAResumedConversation(t *testing.T) {
	call := func(id, name, args string) map[string]any {
		return map[string]any{"id": id, "name": name, "arguments": args}
	}
	o := plainOpts()
	o.Plain = false
	o.Screen = &config.Settings{ViewMode: "focus"}
	o.History = []map[string]any{
		{"role": "user", "content": "the first prompt"},
		{"role": "assistant", "content": "the first answer"},
		{"role": "user", "content": "the second prompt"},
		{"role": "assistant", "content": "I look first.", "tool_calls": []any{call("c1", "bash", `{"command":"make"}`), call("c2", "write", `{"path":"a.txt","content":"a\nb\n"}`)}},
		{"role": "tool", "tool_call_id": "c1", "name": "bash", "content": `{"exit_code":0,"stdout":"built it"}`},
		{"role": "tool", "tool_call_id": "c2", "name": "write", "content": `{"path":"a.txt"}`},
		{"role": "assistant", "content": "the second answer"},
	}
	m := newModel(o)
	m.width, m.height = 100, 40
	v := stripANSI(m.View())
	if !strings.Contains(v, "● Wrote 1 file, ran 1 shell command +2 (ctrl+o") || !strings.Contains(v, "the second answer") || !strings.Contains(v, "❯ the second prompt") {
		t.Errorf("%s", v)
	}
	if strings.Contains(v, "the first") || strings.Contains(v, "I look first") || strings.Contains(v, "built it") {
		t.Errorf("%s", v)
	}
}

// --verbose, viewMode, the last /focus, verbose: the first that says something
// counts.
func TestStartView(t *testing.T) {
	yes := true
	kept := filepath.Join(t.TempDir(), "history.jsonl")
	if err := os.WriteFile(filepath.Join(filepath.Dir(kept), "view.json"), []byte(`{"focus":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		s              config.Settings
		flag           bool
		file           string
		focus, verbose bool
	}{
		"nothing":                 {},
		"kept":                    {file: kept, focus: true},
		"kept over verbose":       {s: config.Settings{Verbose: &yes}, file: kept, focus: true},
		"verbose":                 {s: config.Settings{Verbose: &yes}, verbose: true},
		"viewMode over kept":      {s: config.Settings{ViewMode: "default", Verbose: &yes}, file: kept},
		"viewMode verbose":        {s: config.Settings{ViewMode: "verbose"}, file: kept, verbose: true},
		"viewMode focus":          {s: config.Settings{ViewMode: "focus", Verbose: &yes}, focus: true},
		"an unknown viewMode":     {s: config.Settings{ViewMode: "x"}, file: kept, focus: true},
		"the flag over all of it": {s: config.Settings{ViewMode: "focus"}, flag: true, file: kept, verbose: true},
	} {
		o := plainOpts()
		o.Screen, o.Verbose, o.HistoryFile = &c.s, c.flag, c.file
		if m := newModel(o); m.focused() != c.focus || m.expandTools != c.verbose {
			t.Errorf("%s: focus %v, verbose %v", name, m.focused(), m.expandTools)
		}
	}
}

func TestChangedLines(t *testing.T) {
	for _, c := range []struct {
		name, was, now string
		add, del       int
	}{
		{"edit", "a", "a", 0, 0},
		{"edit", "a\nb\nc\n", "a\nc\n", 0, 1},
		{"edit", "a\nb\nc\nd", "a\nx\nc\ny\nd", 2, 1},
		{"edit", "", "a\nb", 2, 0},
		{"write", "", "a\nb\n", 2, 0},
		{"bash", "a", "b", 0, 0},
	} {
		add, del := changedLines(c.name, map[string]any{"old_string": c.was, "new_string": c.now, "content": c.now})
		if add != c.add || del != c.del {
			t.Errorf("%s %q to %q: +%d -%d", c.name, c.was, c.now, add, del)
		}
	}
}

// Text wraps at maxProseWidth; tables and code go on to the window's edge.
func TestProseWidth(t *testing.T) {
	t.Cleanup(func() { proseWidth.Store(0) })
	o := plainOpts()
	o.Plain = false
	o.Screen = &config.Settings{MaxProseWidth: 40}
	m := newModel(o)
	m.width, m.height = 120, 60
	words := strings.TrimSpace(strings.Repeat("words and ", 12))
	code := strings.Repeat("code_", 18)
	text := words + "\n\n- " + words + "\n\n> " + words + "\n\n```\n" + code + "\n```\n\n| a | b |\n| - | - |\n| " + words[:60] + " | b |\n"
	check := func(how string) {
		t.Helper()
		v := stripANSI(strings.Join(m.displayLines(), "\n"))
		if !strings.Contains(v, code) || !strings.Contains(v, words[:60]) {
			t.Errorf("%s: code or the table is cut:\n%s", how, v)
		}
		for _, l := range strings.Split(v, "\n") {
			if strings.Contains(l, "words and") && !strings.Contains(l, "│") && len([]rune(strings.TrimRight(l, " "))) > 42 {
				t.Errorf("%s: %q is too wide", how, l)
			}
		}
	}
	m.running, m.answer = true, text
	check("while it is written")
	m.running, m.answer = false, ""
	m.history = append(m.history, RenderAssistant(&m.opts, text, flowWidth))
	check("in the conversation")
	m.opts.Screen = &config.Settings{}
	m.setProseWidth()
	if v := stripANSI(strings.Join(m.displayLines(), "\n")); !strings.Contains(v, words[:80]) {
		t.Errorf("still narrow:\n%s", v)
	}
}

func TestAutoScrollOff(t *testing.T) {
	no := false
	run := func(s *config.Settings, scroll int) (before, after string, m model) {
		o := plainOpts()
		o.Screen = s
		m = newModel(o)
		m.width, m.height = 80, 20
		m.addPrompt("a prompt")
		m.startTurn()
		m.running = true
		for range 30 {
			m.history = append(m.history, "a line of before\n")
		}
		m.View()
		m.scroll = scroll
		n := len(m.displayLines())
		top := func() string {
			lines := m.displayLines()
			start, _ := viewRange(len(lines), m.viewportHeight(), m.scroll)
			return strings.Join(lines[start:start+1], "") + "@" + strings.Repeat("|", start)
		}
		before = top()
		mm, _ := m.Update(eventMsg{ev: &core.Event{Type: "model.delta", Data: map[string]any{"text": "one\n\ntwo\n\nthree\n\nfour"}}})
		m = mm.(model)
		if len(m.displayLines()) <= n {
			t.Fatal("nothing was written")
		}
		return before, top(), m
	}
	if before, after, m := run(nil, 0); before == after || m.scroll != 0 {
		t.Errorf("does not follow: %q, %q", before, after)
	}
	for _, scroll := range []int{0, 5} {
		before, after, m := run(&config.Settings{AutoScrollEnabled: &no}, scroll)
		if before != after || m.scroll == 0 {
			t.Errorf("scrolled %d: moved from %q to %q", scroll, before, after)
		}
		// A prompt sent from further up leaves the view there, too.
		at := m.scroll
		m.startTurn()
		if m.scroll != at {
			t.Errorf("scrolled %d: a new turn moves the view", scroll)
		}
	}
}
