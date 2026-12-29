package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// openMenu asks a question of this window's own: no turn waits for it, nothing
// of it goes to the model, and Esc leaves everything as it is.
// choose gets the window as it is then: a model is a value that goes on changing.
func (m *model) openMenu(header, question string, options []core.QuestionOption, choose func(m *model, answer string) tea.Cmd) {
	q := core.Question{Header: header, Question: question, Options: options, Closed: true}
	m.question = &questionSheet{questions: []core.Question{q}, cursor: []int{0}, picked: []map[int]bool{{}}, other: []string{""}, choose: choose}
	m.menuOpen, m.mentionOpen = false, false
}
