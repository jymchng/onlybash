package tui

import (
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// promptInput is the text field of the prompt. textinput.Model has 5 KB and
// its methods take it by value, so each use of one brought the code for a copy
// and room for it in the pointer map of every call nearby (PRD-036). These take
// a pointer; the methods that change the field are textinput's own.
type promptInput struct{ textinput.Model }

//go:noinline
func (p *promptInput) Value() string { return p.Model.Value() }

//go:noinline
func (p *promptInput) Position() int { return p.Model.Position() }

//go:noinline
func (p *promptInput) Focused() bool { return p.Model.Focused() }

func (p *promptInput) View() string { return p.Model.View() }

func (p *promptInput) Update(msg tea.Msg) (cmd tea.Cmd) {
	p.Model, cmd = p.Model.Update(msg)
	return cmd
}

// copied is a model of its own with m's state. The copy is made here so that
// its 9 KB are not in the frame of the function that wants it.
//
//go:noinline
func (m *model) copied() *model {
	c := *m
	return &c
}
