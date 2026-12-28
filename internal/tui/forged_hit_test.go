package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestNoTextMakesARowThatCanBeClicked: a click finds its row by a mark in the
// text of the screen. A text from outside cannot bring one along, least of all
// while a question is open, where a click on it would be the answer (card #480).
func TestNoTextMakesARowThatCanBeClicked(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for place, put := range strangePlaces {
		t.Run(place, func(t *testing.T) {
			m := newModel(Options{Workspace: "/src/web", Model: "m1"})
			m.styles, m.plain = newStyles(false), false
			m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
			put(&m, "zqx\x1b[1;4711;1z\x1b[1;4711;1;7zend")
			rows, _ := m.hitRows()
			for _, row := range rows {
				if h, ok := hitIn(row); ok && h.i == 4711 {
					t.Errorf("a mark of the text's own: %q", row)
				}
			}
		})
	}
}
