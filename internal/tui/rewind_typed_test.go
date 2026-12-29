package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// Whoever goes on writing with the list of /rewind open closes it, and the
// letters stay in order however fast they come.
func TestTypingPastTheRewindList(t *testing.T) {
	m := newModel(plainOpts())
	m.openRewindList([]rewindPrompt{{}, {}}, "")
	if m.rewindPanel == nil {
		t.Fatal("no list")
	}
	var late []tea.Cmd
	for _, r := range "/diff" {
		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m, late = next.(model), append(late, cmd)
	}
	for _, cmd := range late {
		if cmd == nil {
			continue
		}
		if key, ok := cmd().(tea.KeyMsg); ok {
			next, _ := m.Update(key)
			m = next.(model)
		}
	}
	if m.rewindPanel != nil || m.input.Value() != "/diff" {
		t.Errorf("list open %v, prompt %q", m.rewindPanel != nil, m.input.Value())
	}
}
