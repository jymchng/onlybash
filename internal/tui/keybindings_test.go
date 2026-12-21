package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// S34-7: keybindings.json can remap "search" to another key and disable the
// default one with "none".
func TestSearchKeybindingRemapAndDisable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	path := filepath.Join(home, "keybindings.json")
	write := func(contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reload := func(m model) model {
		t.Helper()
		km, err := loadKeybindings()
		if err != nil {
			t.Fatal(err)
		}
		m.keymap = km
		return m
	}

	write(`{"bindings":{"ctrl+g":"search"}}`)
	m := reload(newModel(plainOpts()))
	m.width, m.height = 80, 20
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlG})
	if m.find == nil || !m.find.active {
		t.Fatalf("ctrl+g bound to search did not open it: %+v", m.find)
	}

	// The default key is disabled.
	m.find = nil
	write(`{"bindings":{"ctrl+f":"none"}}`)
	m = reload(m)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlF})
	if m.find != nil {
		t.Fatalf("ctrl+f disabled by keybindings still opened search: %+v", m.find)
	}
}
