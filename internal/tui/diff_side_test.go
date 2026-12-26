package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// sideMsgs runs a command as Bubble Tea does and returns what matters here:
// what was read of git, and the size a program sends itself.
func sideMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	select {
	case msg := <-got:
		switch msg := msg.(type) {
		case tea.BatchMsg:
			var all []tea.Msg
			for _, c := range msg {
				all = append(all, sideMsgs(c)...)
			}
			return all
		case diffReadMsg, tea.WindowSizeMsg:
			return []tea.Msg{msg}
		}
	case <-time.After(20 * time.Second): // git on a busy machine; a tick is shorter
	}
	return nil
}

// sideStep updates the model until nothing more is read.
func sideStep(m model, msg tea.Msg) model {
	next, cmd := m.Update(msg)
	m = next.(model)
	for _, more := range sideMsgs(cmd) {
		m = sideStep(m, more)
	}
	return m
}

func sideDiff(m model) model {
	for _, msg := range sideMsgs(m.execCommandArgs("/diff", "")) {
		m = sideStep(m, msg)
	}
	return m
}

func toolEnd() tea.Msg {
	return eventMsg{ev: &core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c1", "summary": "ok"}}}
}

func sideClick(t *testing.T, m model, text string) model {
	t.Helper()
	for y, l := range strings.Split(stripANSI(m.View()), "\n") {
		if i := strings.LastIndex(l, text); i >= 0 {
			return sideStep(m, tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: ansi.StringWidth(l[:i]), Y: y})
		}
	}
	t.Fatalf("no %q to click:\n%s", text, stripANSI(m.View()))
	return m
}

// sideRig is a repository with one change from before the conversation, and a
// daemon that knows the conversation.
func sideRig(t *testing.T) (start func(width int) model, git func(...string)) {
	t.Helper()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	git = diffRepo(t, dir)
	for _, name := range []string{"early.txt", "main.go", "util.go"} {
		put(t, name, "one\n")
	}
	git("add", ".")
	git("commit", "-qm", "init")
	put(t, "early.txt", "two\n")
	now := time.Now()
	if err := os.Chtimes("early.txt", now.Add(-time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/rewind"):
			_ = json.NewEncoder(w).Encode(map[string]any{"prompts": []map[string]any{{"n": 1, "task_id": "tsk_1", "text": "rename it", "files": 1}}})
		case r.URL.Query().Get("task_id") == "tsk_1":
			_ = json.NewEncoder(w).Encode(map[string]any{"patch": "diff --git a/turn.go b/turn.go\n--- a/turn.go\n+++ b/turn.go\n@@ -1 +1 @@\n-was\n+now\n"})
		case strings.HasSuffix(r.URL.Path, "/diff"):
			_ = json.NewEncoder(w).Encode(map[string]any{"reason": "nothing yet"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "ses_a", "created_at": now.Add(-time.Minute)})
		}
	}))
	t.Cleanup(ts.Close)
	return func(width int) model {
		o := plainOpts()
		o.Client = client.New(ts.URL)
		m := newModel(o)
		m.sessionID = "ses_a"
		m.history = append(m.history, "The conversation goes on here.\n")
		return sideStep(m, tea.WindowSizeMsg{Width: width, Height: 40})
	}, git
}

func sideHas(t *testing.T, m model, what string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(stripANSI(m.View()), w) {
			t.Fatalf("%s: missing %q:\n%s", what, w, stripANSI(m.View()))
		}
	}
}

func sideHasNot(t *testing.T, m model, what string, not ...string) {
	t.Helper()
	for _, w := range not {
		if strings.Contains(stripANSI(m.View()), w) {
			t.Fatalf("%s: has %q:\n%s", what, w, stripANSI(m.View()))
		}
	}
}

func TestDiffBesideConversation(t *testing.T) {
	start, _ := sideRig(t)
	put(t, "main.go", "one\ntwo \x1b[31mred\n")
	m := sideDiff(start(160))
	sideHas(t, m, "open", "main.go", "+two", "✕", "The conversation goes on here.")
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 40 {
		t.Errorf("%d lines in a window of 40", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 160 {
			t.Errorf("a line of %d cells: %q", w, l)
		}
	}
	if strings.Contains(m.View(), "\x1b[31mred") {
		t.Error("an escape of the file reached the screen")
	}
	at := -1 // the panel stands in one column
	for _, l := range lines {
		if i := strings.Index(stripANSI(l), "│"); i >= 0 {
			if c := ansi.StringWidth(stripANSI(l)[:i]); at >= 0 && c != at {
				t.Fatalf("the edge is at %d and at %d:\n%s", at, c, stripANSI(m.View()))
			} else {
				at = c
			}
		}
	}
	// The prompt keeps the keys.
	m = sideStep(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if m.input.Value() != "q" {
		t.Errorf("prompt %q", m.input.Value())
	}
	m = sideStep(m, tea.KeyMsg{Type: tea.KeyBackspace})

	small := sideStep(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	sideHasNot(t, small, "at 100 columns", "main.go")
	if small.width != 100 {
		t.Errorf("the conversation is %d wide", small.width)
	}
	small = sideDiff(small)
	sideHas(t, small, "the dialog at 100 columns", "esc to close")
	small = sideStep(small, tea.KeyMsg{Type: tea.KeyEsc})
	m = sideStep(small, tea.WindowSizeMsg{Width: 110, Height: 40})
	sideHas(t, m, "wide again", "main.go", "✕")
	m = sideDiff(m)
	sideHasNot(t, m, "closed", "main.go", "✕")
	if m.width != 110 {
		t.Errorf("closed: the conversation is %d wide", m.width)
	}
	m = sideClick(t, sideDiff(m), "✕")
	sideHasNot(t, m, "closed by a click", "main.go", "✕")

	t.Chdir(t.TempDir())
	m = sideDiff(start(160))
	sideHas(t, m, "outside git", "Not a git repository")
	sideHasNot(t, m, "outside git", "✕")
}

func TestDiffBesideFollows(t *testing.T) {
	start, git := sideRig(t)
	m := sideDiff(start(160))
	sideHasNot(t, m, "nothing yet", "main.go")
	put(t, "main.go", "one\ntwo\n")
	m = sideStep(m, toolEnd())
	sideHas(t, m, "after a command", "main.go", "+two")

	// One read at a time: what ends meanwhile is read after it.
	next, first := m.Update(toolEnd())
	next, second := next.(model).Update(toolEnd())
	put(t, "util.go", "changed\n")
	read := sideMsgs(first)
	if len(read) != 1 || len(sideMsgs(second)) != 0 {
		t.Fatalf("%d reads, then %d", len(read), len(sideMsgs(second)))
	}
	next, again := next.(model).Update(read[0])
	if more := sideMsgs(again); len(more) != 1 {
		t.Fatalf("%d reads after the first", len(more))
	} else {
		m = sideStep(next.(model), more[0])
	}
	sideHas(t, m, "both", "util.go")

	// An unfinished merge leaves it as it is.
	git("rev-parse", "HEAD")
	put(t, filepath.Join(".git", "MERGE_HEAD"), "x\n")
	put(t, "incoming.txt", "x\n")
	m = sideStep(m, toolEnd())
	sideHas(t, m, "in a merge", "main.go")
	sideHasNot(t, m, "in a merge", "incoming.txt")
	if err := os.Remove(filepath.Join(".git", "MERGE_HEAD")); err != nil {
		t.Fatal(err)
	}
	m = sideStep(m, toolEnd())
	sideHas(t, m, "after the merge", "incoming.txt")
}

func TestDiffBesideOpensItself(t *testing.T) {
	start, _ := sideRig(t)
	m := sideStep(start(144), toolEnd())
	sideHasNot(t, m, "no change yet", "✕")
	put(t, "main.go", "one\ntwo\n")
	m = sideStep(m, toolEnd())
	sideHas(t, m, "the first change", "✕", "main.go", "+two")
	narrow := sideStep(start(143), toolEnd())
	sideHasNot(t, narrow, "143 columns", "✕")

	m = sideDiff(m)
	sideHasNot(t, sideStep(m, toolEnd()), "closed", "✕")
	sideHasNot(t, sideStep(start(200), toolEnd()), "a later conversation", "✕")
	sideDiff(start(160))
	sideHas(t, sideStep(start(110), toolEnd()), "opened once with /diff", "✕", "main.go")
	sideHasNot(t, sideStep(start(109), toolEnd()), "109 columns", "✕")
}

func TestDiffBesideControls(t *testing.T) {
	start, git := sideRig(t)
	put(t, "main.go", "one\ntwo\n")
	m := sideDiff(start(160))
	sideHas(t, m, "folded", "1 file from before")
	sideHasNot(t, m, "folded", "early.txt")
	m = sideClick(t, m, "1 file from before")
	sideHas(t, m, "unfolded", "early.txt")
	m = sideClick(t, m, "From before this conversation")
	sideHasNot(t, m, "folded again", "early.txt")

	m = sideClick(t, m, "[ask]")
	if v := m.composedInput(); !strings.Contains(v, "[Pasted text #1") || !strings.Contains(m.pastes[1], "Changes of main.go") {
		t.Errorf("prompt %q, %v", v, m.pastes)
	}
	sideHas(t, m, "asked", "asked ✓")
	m.clearDraft()
	sideHas(t, m, "the prompt was sent", "[ask]")

	turn := sideClick(t, m, "source")
	turn = sideStep(sideStep(turn, tea.KeyMsg{Type: tea.KeyDown}), tea.KeyMsg{Type: tea.KeyEnter})
	sideHas(t, turn, "one turn", "turn.go", "T1 rename it", "+now")
	sideHasNot(t, turn, "one turn", "main.go", "[ask]")
	sideHas(t, sideStep(turn, toolEnd()), "read again", "turn.go")
	m = sideClick(t, sideClick(t, turn, "source"), "Current")
	sideHas(t, m, "the working tree again", "main.go")

	chord := func(m model) model {
		return sideStep(sideStep(m, tea.KeyMsg{Type: tea.KeyCtrlX}), tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b")})
	}
	m = chord(m)
	sideHas(t, m, "ctrl+x b", "Uncommitted changes", "early.txt")
	sideHas(t, sideDiff(start(160)), "kept", "Uncommitted changes")
	m = chord(m)
	sideHas(t, m, "ctrl+x b twice", "Changes of this branch")
	m = chord(m)
	sideHas(t, m, "ctrl+x b three times", "1 file from before")

	// A long list scrolls by itself, and so do the changes.
	for _, c := range "abcdefghijklmnopqrstuvwxyz" {
		put(t, "f"+string(c)+".txt", "text of "+string(c)+"\n")
	}
	git("status")
	m = sideStep(m, toolEnd())
	row := func(m model) string {
		lines := strings.Split(stripANSI(m.View()), "\n")
		return lines[slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "files changed") })+1]
	}
	if !strings.Contains(row(m), "fa.txt") {
		t.Fatalf("first row %q", row(m))
	}
	down := sideStep(m, tea.KeyMsg{Type: tea.KeyCtrlDown})
	if !strings.Contains(row(down), "fb.txt") {
		t.Errorf("after ctrl+down %q", row(down))
	}
	if up := sideStep(down, tea.KeyMsg{Type: tea.KeyUp, Alt: true}); !strings.Contains(row(up), "fa.txt") {
		t.Errorf("after alt+up %q", row(up))
	}
	sideHas(t, m, "at the top", "+text of a")
	sideHas(t, sideClick(t, m, "fh.txt"), "jumped", "+text of h")
	for range 3 {
		m = sideStep(m, tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, X: 150, Y: 30})
	}
	sideHasNot(t, m, "scrolled", "+text of a")
	if m.scroll != 0 {
		t.Error("the conversation scrolled")
	}
}

// A conversation that was scrolled up stays where it was when the panel opens
// or closes, and one with emoji keeps the panel in its column.
func TestDiffBesideKeepsPlace(t *testing.T) {
	start, _ := sideRig(t)
	m := start(150)
	for i := range 60 {
		m.history = append(m.history, fmt.Sprintf("Answer %d 👩‍💻 ", i)+strings.Repeat("of many words ", 20)+"\n\n")
	}
	m = sideStep(m, tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, X: 5, Y: 5})
	for range 20 {
		m = sideStep(m, tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, X: 5, Y: 5})
	}
	first := func(m model) string {
		f := strings.Fields(strings.TrimSpace(ansi.Truncate(strings.Split(stripANSI(m.View()), "\n")[0], 60, "")))
		return strings.Join(f[:min(3, len(f))], " ")
	}
	at := first(m)
	put(t, "main.go", "one\ntwo\n")
	m = sideStep(m, toolEnd())
	sideHas(t, m, "open", "✕")
	if got := first(m); got != at {
		t.Errorf("open: the view begins with %q, not %q", got, at)
	}
	if !strings.Contains(m.View(), fmt.Sprintf("\x1b[%dG", m.width+1)) {
		t.Error("a row with joined emoji does not say where the panel begins")
	}
	if got := first(sideDiff(m)); got != at {
		t.Errorf("closed: the view begins with %q, not %q", got, at)
	}
}

// The panel's keys can be bound as in Claude Code.
func TestDiffBesideKeybindings(t *testing.T) {
	start, _ := sideRig(t)
	put(t, keybindingsPath(), `{"bindings":[{"context":"DiffPanel","bindings":{"ctrl+y":"app:cycleDiffBase"}},{"context":"Global","bindings":{"alt+d":"app:toggleReplTab","alt+j":"app:diffFileListDown"}}]}`)
	for _, why := range KeybindingProblems() {
		t.Error(why)
	}
	m := sideStep(start(160), tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d"), Alt: true})
	sideHas(t, m, "alt+d", "✕", "Changes since this conversation began")
	sideHas(t, sideStep(m, tea.KeyMsg{Type: tea.KeyCtrlY}), "ctrl+y", "Uncommitted changes")
}

// Whatever a row is made of, the last filter is before the screen, as it is
// for the conversation.
func TestDiffBesideIsFiltered(t *testing.T) {
	start, _ := sideRig(t)
	put(t, "main.go", "one\ntwo\n")
	m := sideDiff(start(160))
	m.side.d.err = "a\x1b]52;c;eA==\x07b\x1b[2Jc" // what git says on stderr
	if v := m.View(); strings.Contains(v, "\x1b]52") || strings.Contains(v, "\x1b[2J") || !strings.Contains(stripANSI(v), "abc") {
		t.Errorf("%q", v)
	}
}
