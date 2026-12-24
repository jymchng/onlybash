package tui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func pressAll(t *testing.T, m model, keys ...string) model {
	t.Helper()
	for _, k := range keys {
		m = update(t, m, keyMsg(k))
	}
	return m
}

// Card #407: ctrl+_ takes back the last edit, a typed word at a time.
func TestUndoInThePrompt(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m = pressAll(t, m, "o", "n", "e", " ", "t", "w", "o", "ctrl+w")
	for _, want := range []string{"one two", "one ", "", ""} {
		m = pressAll(t, m, "ctrl+_")
		if got := m.input.Value(); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	// Over a line break, with the cursor where it was.
	m = pressAll(t, m, "a", "ctrl+j", "b", "ctrl+u")
	m = pressAll(t, m, "ctrl+_")
	if got := m.composedInput(); got != "a\nb" || m.input.Position() != 1 {
		t.Fatalf("%q at %d", got, m.input.Position())
	}
}

// ctrl+y puts back what was deleted, alt+y what was deleted before that, and
// alt+d deletes a word of letters and digits.
func TestYankInThePrompt(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m.input.SetValue("cat src/foo.ts now")
	m.input.CursorEnd()
	m = pressAll(t, m, "ctrl+w", "ctrl+a", "alt+d", "alt+d")
	if got := m.input.Value(); got != "/foo.ts " {
		t.Fatalf("alt+d: %q", got)
	}
	m = pressAll(t, m, "alt+y") // not after ctrl+y
	for _, step := range [][2]string{{"ctrl+y", " src/foo.ts "}, {"alt+y", "cat/foo.ts "}, {"alt+y", "now/foo.ts "}, {"alt+y", " src/foo.ts "}} {
		if m = pressAll(t, m, step[0]); m.input.Value() != step[1] {
			t.Fatalf("%s: %q, want %q", step[0], m.input.Value(), step[1])
		}
	}
}

func TestEscTwice(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m.input.SetValue("a draft")
	m = pressAll(t, m, "esc")
	if m.input.Value() != "a draft" || m.notice() != "esc again to clear" {
		t.Fatalf("%q %q", m.input.Value(), m.notice())
	}
	late := m
	late.escAt = time.Now().Add(-2 * escTwiceWait)
	if late = pressAll(t, late, "esc"); late.input.Value() == "" {
		t.Error("a late esc cleared the draft")
	}
	m = pressAll(t, m, "esc")
	if m.input.Value() != "" || strings.Contains(stripANSI(strings.Join(m.history, "")), "rewind") {
		t.Fatalf("%q", m.input.Value())
	}
	if m = pressAll(t, m, "up"); m.input.Value() != "a draft" {
		t.Errorf("history has %q", m.input.Value())
	}
	m.input.Reset()
	if m = pressAll(t, m, "esc", "x", "backspace", "esc"); strings.Contains(strings.Join(m.history, ""), "rewind") {
		t.Error("a key between them does not count")
	}
	m.escAt = time.Time{}
	// Two that the terminal sent as one.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc, Alt: true})
	if out := strings.Join(m.history, ""); !strings.Contains(out, "/rewind") {
		t.Errorf("no /rewind:\n%s", out)
	}
}

func TestTaskListKey(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m.todos = []todoItem{{Content: "write it", Status: "pending"}}
	shown := func() bool { out, _ := m.layout(); return strings.Contains(out, "□ write it") }
	m.running = true
	for i, want := range []bool{true, false, true} {
		if shown() != want {
			t.Fatalf("while a turn runs, step %d", i)
		}
		m = pressAll(t, m, "ctrl+t")
	}
	m.running = false
	if shown() {
		t.Error("hidden stays hidden")
	}
	if m = pressAll(t, m, "ctrl+t"); !shown() {
		t.Error("ctrl+t shows it without a turn")
	}
}

func TestEffortKeys(t *testing.T) {
	t.Setenv("ONLYBASH_EFFORT_LEVEL", "")
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m.input.SetValue("draft")
	for _, step := range [][2]string{{"shift+up", "high"}, {"shift+up", "xhigh"}, {"shift+down", "high"}} {
		if m = pressAll(t, m, step[0]); m.opts.EffortLevel() != step[1] {
			t.Fatalf("%s: %q", step[0], m.opts.EffortLevel())
		}
	}
	m = pressAll(t, m, "ctrl+x", "-", "ctrl+x", "-", "ctrl+x", "-")
	if m.opts.EffortLevel() != "low" || m.notice() != "Effort is already low" || m.input.Value() != "draft" {
		t.Errorf("%q %q %q", m.opts.EffortLevel(), m.notice(), m.input.Value())
	}
	m = pressAll(t, m, "ctrl+x", "=")
	if m.opts.EffortLevel() != "medium" {
		t.Errorf("%q", m.opts.EffortLevel())
	}
	m = pressAll(t, m, "ctrl+x")
	m.chordAt = time.Now().Add(-2 * chordWait)
	if m = pressAll(t, m, "="); m.input.Value() != "draft=" {
		t.Errorf("after the wait the key is typed: %q", m.input.Value())
	}
	if m = pressAll(t, m, "alt+p"); m.picker == nil || m.input.Value() != "draft=" {
		t.Error("alt+p opens the model picker and keeps the draft")
	}
}

// The transcript view: whole inputs and outputs, when and which model, its
// keys, and the way back.
func TestTranscriptView(t *testing.T) {
	t.Parallel()
	var out []string
	for i := range 60 {
		out = append(out, "row"+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":1,"entries":[
{"role":"user","content":"first prompt","timestamp":"2026-01-02T03:04:05Z"},
{"role":"assistant","reasoning":{"text":"let me think"},"model":"model-x","timestamp":"2026-01-02T03:04:06Z","tool_calls":[{"id":"c1","name":"bash","arguments":"{\"command\":\"make a\\nmake b\"}"}]},
{"role":"tool","tool_call_id":"c1","name":"bash","content":"{\"stdout\":\"` + strings.Join(out, `\\n`) + `\",\"exit_code\":0}","timestamp":"2026-01-02T03:04:07Z"},
{"role":"assistant","content":"The answer.","model":"model-y","timestamp":"2026-01-02T03:04:08Z"},
{"role":"user","content":"second prompt","timestamp":"2036-01-02T03:04:05Z"}]}`))
	}))
	defer srv.Close()
	m := newModel(plainOpts())
	m.width, m.height, m.sessionID = 90, 20, "ses_1"
	m.opts.Client = client.New(srv.URL)
	m.input.SetValue("draft")
	m.history = append(m.history, m.errorLine("the provider said no"))
	next, cmd := m.Update(keyMsg("ctrl+o"))
	m = next.(model)
	for _, msg := range drain(t, cmd) {
		m = update(t, m, msg)
	}
	text := strings.Join(m.displayLines(), "\n")
	at := -1
	for _, want := range []string{"❯ first prompt", " · model-x\n", "let me think", "● Bash(make a …)", "     make b\n", "  ⎿  rowaa\n", "     rowhc\n", " · model-y\n", "● The answer.", "✗ the provider said no", "❯ second prompt"} {
		i := strings.Index(text, want)
		if i <= at {
			t.Fatalf("%q at %d after %d in:\n%s", want, i, at, text)
		}
		at = i
	}
	view := func() string { o, _ := m.layout(); return o }
	if !strings.Contains(view(), "❯ second prompt") || !strings.Contains(view(), "ctrl+o or esc to close") {
		t.Fatalf("opens at the end:\n%s", view())
	}
	m = pressAll(t, m, "{", "{")
	if !strings.HasPrefix(view(), "❯ first prompt") {
		t.Fatalf("{ goes to the prompt before:\n%s", view())
	}
	m = pressAll(t, m, "G", "/", "r", "o", "w", "b", "a", "enter")
	if m.find == nil || m.find.active || !strings.Contains(view(), "rowba") || !strings.Contains(view(), "1/1") {
		t.Fatalf("search:\n%s", view())
	}
	if m = pressAll(t, m, "?"); !strings.Contains(view(), "v to open in $EDITOR") {
		t.Fatalf("keys:\n%s", view())
	}
	m = pressAll(t, m, "[")
	if v := m.View(); strings.Contains(v, "row") || !strings.Contains(v, "esc to return") {
		t.Fatalf("written to the terminal:\n%s", v)
	}
	m = pressAll(t, m, "q")
	if m.transcript != nil || m.find != nil || m.scroll != 0 || m.input.Value() != "draft" {
		t.Fatalf("back: %v %d %q", m.find, m.scroll, m.input.Value())
	}
}

func TestLatestAgentKey(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 90, 20
	if m = pressAll(t, m, "ctrl+x", "a"); m.viewKey != "" || m.input.Value() != "" {
		t.Fatalf("%q %q", m.viewKey, m.input.Value())
	}
	m.subagents = []subagentEntry{{TaskID: "t1", State: core.TaskRunning}, {TaskID: "t2", State: core.TaskRunning}}
	if m = pressAll(t, m, "ctrl+x", "a"); m.viewKey != "t2" {
		t.Fatalf("%q", m.viewKey)
	}
}
