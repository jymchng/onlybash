package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Card #504: a changed keybindings.json counted only after /keybindings.
func TestChangedKeybindingsCount(t *testing.T) {
	m, _ := bindKeys(t, `{"context":"Chat","bindings":{"ctrl+e":"command:help"}}`)
	path := filepath.Join(os.Getenv("ONLYBASH_HOME"), "keybindings.json")
	at := time.Now().Add(-time.Hour)
	edit := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Minute)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		m.aside.keys.looked = time.Time{}
	}
	key := func() { // one that does nothing by itself
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyF12})
		m = next.(model)
	}
	has := func(k string) bool { _, ok := m.binding(k, []string{"Chat"}); return ok }
	key()
	if !has("ctrl+e") || m.toast != "" {
		t.Fatalf("at the start: %v, %q", m.keymap, m.toast)
	}
	edit(`{"bindings":[{"context":"Chat","bindings":{"ctrl+q":"command:help","ctrl+e":"chat:noSuch"}}]}`)
	key()
	if has("ctrl+e") || !has("ctrl+q") || !strings.Contains(m.toast, "1 without effect") {
		t.Errorf("after a change: %v, %q", m.keymap, m.toast)
	}
	edit(`{"bindings":[{"context":"Chat",`)
	key()
	if !has("ctrl+q") || !strings.Contains(m.toast, "stay as they were") {
		t.Errorf("a file with a mistake: %v, %q", m.keymap, m.toast)
	}
	m.toast = ""
	m.aside.keys.looked = time.Time{}
	key()
	if m.toast != "" {
		t.Errorf("said twice: %q", m.toast)
	}
	// A click stands for a key: what it reads stays.
	edit(`{"bindings":[{"context":"Chat","bindings":{"ctrl+t":"command:help"}}]}`)
	m.press(tea.KeyMsg{Type: tea.KeyF12})
	if !has("ctrl+t") || has("ctrl+q") {
		t.Errorf("after a click: %v", m.keymap)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m.aside.keys.looked = time.Time{}
	key()
	if has("ctrl+t") {
		t.Errorf("the file is gone: %v", m.keymap)
	}
	m.aside.keys = keysFile{} // safe mode
	edit(`{"bindings":[{"context":"Chat","bindings":{"ctrl+t":"command:help"}}]}`)
	key()
	if has("ctrl+t") {
		t.Error("read in safe mode")
	}
}
