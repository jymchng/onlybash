package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/memory"
)

func TestMemoryPanelNotes(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "settings.json"))
	t.Setenv("ONLYBASH_DISABLE_AUTO_MEMORY", "")
	opts := plainOpts()
	opts.Workspace = t.TempDir()
	_, notes, err := config.ProjectMemory(opts.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two"} {
		if _, err := notes.Put(t.Context(), &memory.Note{Name: name, Kind: "feedback", About: "About " + name, Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	m := newModel(opts)
	m.width, m.height = 100, 40
	m.execCommand("/memory")
	p := m.memoryPanel
	view := m.View()
	if !strings.Contains(view, "Note · one.md") || !strings.Contains(view, "feedback · 20") || !strings.Contains(view, "· About two") {
		t.Fatalf("%s", view)
	}
	d := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")}
	p.selected = p.keptAt // MEMORY.md itself
	m = pressKeys(t, m, d, d)
	if len(notes.List()) != 2 || m.memoryPanel.deleting != 0 {
		t.Fatal("deleted without a note chosen")
	}
	// Any other key takes the question back.
	m = pressKeys(t, m, kDown, d)
	if !strings.Contains(m.View(), "d again deletes this note") {
		t.Fatalf("%s", m.View())
	}
	m = pressKeys(t, m, kEsc)
	if m.memoryPanel == nil {
		t.Fatal("Esc closed the panel in place of the question")
	}
	m = pressKeys(t, m, d, kDown, kUp, d)
	if len(notes.List()) != 2 {
		t.Fatal("deleted after another key")
	}
	m = pressKeys(t, m, d)
	list := notes.List()
	index, _, _ := notes.Read()
	if len(list) != 1 || list[0].Name != "two" || strings.Contains(index, "one.md") || strings.Contains(m.View(), "one.md") {
		t.Errorf("%+v, index %q\n%s", list, index, m.View())
	}
}
