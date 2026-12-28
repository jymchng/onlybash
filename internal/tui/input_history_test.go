package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestUpRecallsInputHistory: ↑ shows earlier input, newest first, across
// sessions of the same project; ↓ goes forward and back to the draft.
func TestUpRecallsInputHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	o := plainOpts()
	o.HistoryFile = path
	appendInputHistory(path, o.Workspace, "from an earlier session")
	appendInputHistory(path, "/other/project", "not this project")
	m := newModel(o)
	m.width, m.height = 100, 40
	m.recordInput("first")
	m.recordInput("/help")
	m.input.SetValue("draft")

	press := func(k tea.KeyType) {
		next, _ := m.Update(tea.KeyMsg{Type: k})
		m = next.(model)
	}
	for _, want := range []string{"/help", "first", "from an earlier session", "from an earlier session"} {
		press(tea.KeyUp)
		if got := m.input.Value(); got != want {
			t.Fatalf("up: %q, want %q", got, want)
		}
	}
	for _, want := range []string{"first", "/help", "draft"} {
		press(tea.KeyDown)
		if got := m.input.Value(); got != want {
			t.Fatalf("down: %q, want %q", got, want)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), `"display":"first"`) || strings.Count(string(b), "\n") != 4 {
		t.Fatalf("history file: %s %v", b, err)
	}
	// A new session of the project starts with all of it.
	if got := loadInputHistory(path, o.Workspace); len(got) != 3 || got[2].Display != "/help" {
		t.Fatalf("reloaded %v", got)
	}
}
