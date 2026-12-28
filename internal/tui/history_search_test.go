package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func writeHistory(t testing.TB, path string, entries ...historyEntry) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, e := range entries {
		b, _ := json.Marshal(e)
		_, _ = f.Write(append(b, '\n'))
	}
}

func typeKeys(m model, keys ...string) model {
	for _, k := range keys {
		var msg tea.KeyMsg
		if km, ok := keyMsgFor(k); ok && len([]rune(k)) > 1 {
			msg = km
		} else {
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		next, _ := m.Update(msg)
		m = next.(model)
	}
	return m
}

// searchScreen is the open list as text, without the prompt under it.
func searchScreen(m model) string {
	v := stripANSI(m.View())
	i := strings.Index(v, "Search prompts")
	if i < 0 {
		return ""
	}
	return v[i:]
}

// Ctrl+R lists the prompts, newest first, with the start of the chosen one
// below; Enter and Tab put it in the prompt unsent, Esc leaves everything as
// it was, and Ctrl+S goes through the scopes (PRD-051, card #454).
func TestHistorySearch(t *testing.T) {
	hist := filepath.Join(t.TempDir(), "history.jsonl")
	o := plainOpts()
	o.HistoryFile, o.Workspace, o.SessionID = hist, "/proj", "ses_1"
	now := time.Now().UnixMilli()
	ago := func(min int64) int64 { return now - min*60_000 }
	writeHistory(t, hist,
		historyEntry{Display: "deploy staging", Project: "/proj", Timestamp: ago(180)},
		historyEntry{Display: "run tests", Project: "/proj", Timestamp: ago(120)},
		historyEntry{Display: "deploy other", Project: "/elsewhere/app", Timestamp: ago(90)},
		historyEntry{Display: "deploy prod\nto the new cluster\nand watch it", Project: "/proj", Timestamp: ago(60)},
	)
	m := newModel(o)
	m.width, m.height = 100, 40
	m.setComposed("my draft")
	m.input.SetCursor(2)
	m = typeKeys(m, "ctrl+r")
	wantView(t, searchScreen(m), "this project", "❯ deploy prod ⏎ to the new cluster ⏎ and watch it", "1 hour ago", "run tests", "deploy staging", "3 hours ago", "\n  deploy prod", "\n  to the new cluster", "enter")
	m = typeKeys(m, "d", "e", "p")
	if v := searchScreen(m); strings.Contains(v, "run tests") || strings.Contains(v, "deploy other") {
		t.Fatalf("not filtered:\n%s", v)
	}
	m = typeKeys(m, "down")
	wantView(t, searchScreen(m), "  deploy prod", "❯ deploy staging")
	m = typeKeys(m, "up")
	wantView(t, searchScreen(m), "❯ deploy prod", "  deploy staging")
	m = typeKeys(m, "ctrl+r", "ctrl+s")
	wantView(t, searchScreen(m), "all projects", "deploy prod", "deploy other", "app", "deploy staging")
	m = typeKeys(m, "ctrl+s")
	wantView(t, searchScreen(m), "this conversation", "No prompt")
	m = typeKeys(m, "ctrl+s")
	wantView(t, searchScreen(m), "this project", "❯ deploy prod")
	m = typeKeys(m, "esc")
	if m.histSearch != nil || m.input.Value() != "my draft" || m.input.Position() != 2 {
		t.Fatalf("esc: input %q at %d", m.input.Value(), m.input.Position())
	}
	for _, key := range []string{"enter", "tab"} {
		m = typeKeys(m, "ctrl+r", "s", "t", "a", "g", key)
		if m.histSearch != nil || m.input.Value() != "deploy staging" || m.running {
			t.Fatalf("%s: search %v input %q running %v", key, m.histSearch, m.input.Value(), m.running)
		}
		m.setComposed("")
	}
	m = typeKeys(m, "ctrl+r")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("stag")}) // typed fast
	if m = next.(model); !strings.Contains(searchScreen(m), "Search: stag") || m.input.Value() != "" {
		t.Fatalf("in the prompt: %q\n%s", m.input.Value(), searchScreen(m))
	}
	m = typeKeys(m, "esc", "ctrl+r", "z", "z", "enter") // nothing matches
	if m.histSearch != nil || m.input.Value() != "" {
		t.Fatalf("enter without a match: %q", m.input.Value())
	}
}

// Words are found in any order, and marked where they are, also when the row
// has no room for the start of a long prompt.
func TestHistorySearchMarksWords(t *testing.T) {
	hist := filepath.Join(t.TempDir(), "history.jsonl")
	o := plainOpts()
	o.HistoryFile, o.Workspace = hist, "/proj"
	writeHistory(t, hist, historyEntry{Display: strings.Repeat("a long way ", 20) + "to the Gateway at last", Project: "/proj"},
		historyEntry{Display: "gateway only", Project: "/proj"})
	m := newModel(o)
	m.width, m.height = 60, 30
	m = typeKeys(m, "ctrl+r", "l", "a", "s", "t", "space", "g", "a", "t", "e")
	v := searchScreen(m)
	wantView(t, v, "❯ …", "Gateway at last")
	if strings.Contains(v, "gateway only") {
		t.Fatalf("one of two words is enough:\n%s", v)
	}
	for _, l := range strings.Split(v, "\n") {
		if ansi.StringWidth(l) > 60 {
			t.Errorf("too wide: %q", l)
		}
	}
}

// What was pasted is found by a word of it and comes back whole, in another
// terminal too; a prompt belongs to its conversation from the first one on.
func TestHistoryKeepsPastesAndConversation(t *testing.T) {
	hist := filepath.Join(t.TempDir(), "history.jsonl")
	o := plainOpts()
	o.HistoryFile, o.Workspace = hist, "/proj"
	m := newModel(o)
	m.width, m.height = 100, 40
	paste := "line one\npanic: runtime error zebra\nline three\nline four\nline five"
	send := func(text string) {
		m.recordInput(text)
		m.running = true
		next, _ := m.Update(nil)
		m = next.(model)
		m.sessionID = "ses_new" // the server's answer
		next, _ = m.Update(nil)
		m = next.(model)
		m.running = false
	}
	m.handlePaste(paste)
	m.input.SetValue("why? " + m.input.Value())
	send(m.composedInput())
	m.setComposed("")
	m = typeKeys(m, "ctrl+r", "z", "e", "b", "r", "a")
	wantView(t, searchScreen(m), "❯ why? [Pasted text #1 +4 lines]", "zebra")

	o.SessionID = "ses_new"
	next := newModel(o)
	next.width, next.height = 100, 40
	next.handlePaste("1\n2\n3\n4\n5") // its number is taken here
	next.setComposed("")
	next = typeKeys(next, "ctrl+r", "z", "e", "b", "r", "a", "ctrl+s", "ctrl+s")
	wantView(t, searchScreen(next), "this conversation", "❯ why?")
	next = typeKeys(next, "enter")
	if got := next.expandPastes(next.composedInput()); got != "why? "+paste {
		t.Fatalf("from the list: %q", got)
	}
	next.setComposed("")
	next.histPos = -1
	next = typeKeys(next, "up")
	if got := next.expandPastes(next.composedInput()); got != "why? "+paste {
		t.Fatalf("with up: %q", got)
	}
}

// Large pastes do not make the file grow for ever: older ones go first.
func TestCompactHistoryDropsOldPastes(t *testing.T) {
	t.Setenv("ONLYBASH_HISTORY_MAX_BYTES", "4000")
	hist := filepath.Join(t.TempDir(), "history.jsonl")
	for _, name := range []string{"old", "new"} {
		appendHistory(hist, historyEntry{Display: name + " [Pasted text #1]", Project: "/a", Pastes: map[int]string{1: strings.Repeat("x", 1500)}})
	}
	if err := compactHistory(hist); err != nil {
		t.Fatal(err)
	}
	got := readHistoryBackward(hist, "/a", 10)
	if len(got) != 2 || len(got[0].Pastes) != 1 || len(got[1].Pastes) != 0 {
		t.Fatalf("%+v", got)
	}
}

// S51-3: loading the newest entries does not depend on the file's size.
func TestHistoryLoadBackward(t *testing.T) {
	dir := t.TempDir()
	hist := filepath.Join(dir, "history.jsonl")
	var es []historyEntry
	for i := 0; i < 200_000; i++ {
		es = append(es, historyEntry{Display: fmt.Sprintf("prompt %d with some padding text", i), Project: fmt.Sprintf("/p%d", i%200)})
	}
	writeHistory(t, hist, es...)
	start := time.Now()
	got := loadInputHistory(hist, "/p7")
	took := time.Since(start)
	if len(got) != historyLimit || got[len(got)-1].Display != "prompt 199807 with some padding text" {
		t.Fatalf("got %d, last %q", len(got), got[len(got)-1].Display)
	}
	if got[0].Display != fmt.Sprintf("prompt %d with some padding text", 199807-200*(historyLimit-1)) {
		t.Fatalf("oldest %q", got[0].Display)
	}
	t.Logf("loaded %d of %d entries in %s", len(got), len(es), took)
}

// S51-4: compaction keeps the newest per project and overall, and keeps
// lines appended during it.
func TestCompactHistory(t *testing.T) {
	dir := t.TempDir()
	hist := filepath.Join(dir, "history.jsonl")
	var es []historyEntry
	for i := 0; i < historyKeepPerProject+50; i++ {
		es = append(es, historyEntry{Display: fmt.Sprintf("a%d", i), Project: "/a"})
	}
	es = append(es, historyEntry{Display: "b0", Project: "/b"})
	writeHistory(t, hist, es...)
	if err := compactHistory(hist); err != nil {
		t.Fatal(err)
	}
	a := readHistoryBackward(hist, "/a", 1_000_000)
	if len(a) != historyKeepPerProject || a[0].Display != fmt.Sprintf("a%d", historyKeepPerProject+49) {
		t.Fatalf("kept %d of /a, newest %q", len(a), a[0].Display)
	}
	if b := readHistoryBackward(hist, "/b", 10); len(b) != 1 {
		t.Fatalf("/b lost: %v", b)
	}
	if _, err := os.Stat(hist + ".lock"); !os.IsNotExist(err) {
		t.Fatal("lock left behind")
	}
	// A held lock means someone else is compacting: leave the file alone.
	_ = os.WriteFile(hist+".lock", nil, 0o600)
	if err := compactHistory(hist); err == nil {
		t.Fatal("compacted under another's lock")
	}
}

func benchHistoryFile(b *testing.B) string {
	b.Helper()
	hist := filepath.Join(b.TempDir(), "history.jsonl")
	var es []historyEntry
	for i := 0; i < 400_000; i++ {
		es = append(es, historyEntry{Display: fmt.Sprintf("prompt %d %s", i, strings.Repeat("x", 80)), Project: fmt.Sprintf("/projects/p%03d", i%200), Timestamp: int64(i)})
	}
	writeHistory(b, hist, es...)
	return hist
}

// About 52 MB, 400,000 entries over 200 projects.
func BenchmarkHistoryLoad50MB(b *testing.B) {
	hist := benchHistoryFile(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = loadInputHistory(hist, "/projects/p042")
	}
}
