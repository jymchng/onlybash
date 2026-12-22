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

// PRD-051 S51-1/S51-2: ctrl+r finds the newest match, steps older, enter
// fills the input unsent, esc restores the draft, tab widens the scope.
func TestHistorySearch(t *testing.T) {
	dir := t.TempDir()
	hist := filepath.Join(dir, "history.jsonl")
	o := plainOpts()
	o.HistoryFile, o.Workspace = hist, "/proj"
	writeHistory(t, hist,
		historyEntry{Display: "deploy staging", Project: "/proj"},
		historyEntry{Display: "run tests", Project: "/proj"},
		historyEntry{Display: "deploy prod", Project: "/proj"},
		historyEntry{Display: "deploy other", Project: "/elsewhere"},
	)
	m := newModel(o)
	m.setComposed("my draft")
	m = typeKeys(m, "ctrl+r", "d", "e", "p")
	if m.histSearch == nil || m.histSearch.match() != "deploy prod" {
		t.Fatalf("first match %+v", m.histSearch)
	}
	if !strings.Contains(stripANSI(m.View()), "(reverse-i-search)'dep': deploy prod") {
		t.Fatalf("search line missing:\n%s", stripANSI(m.View()))
	}
	m = typeKeys(m, "ctrl+r")
	if got := m.histSearch.match(); got != "deploy staging" {
		t.Fatalf("older match %q", got)
	}
	m = typeKeys(m, "tab")
	if got := m.histSearch.match(); got != "deploy other" {
		t.Fatalf("all-projects match %q", got)
	}
	m = typeKeys(m, "tab", "enter")
	if m.histSearch != nil || m.input.Value() != "deploy prod" || m.running {
		t.Fatalf("enter: search %v input %q running %v", m.histSearch, m.input.Value(), m.running)
	}
	m = typeKeys(m, "ctrl+r", "x", "esc")
	if m.histSearch != nil || m.input.Value() != "deploy prod" {
		t.Fatalf("esc: input %q", m.input.Value())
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
	if len(got) != historyLimit || got[len(got)-1] != "prompt 199807 with some padding text" {
		t.Fatalf("got %d, last %q", len(got), got[len(got)-1])
	}
	if got[0] != fmt.Sprintf("prompt %d with some padding text", 199807-200*(historyLimit-1)) {
		t.Fatalf("oldest %q", got[0])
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
