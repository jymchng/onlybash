package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #504: "/plan open" sent the word "open" to the model as a prompt.
func TestPlanOpen(t *testing.T) {
	start := func(width int) model {
		m := newModel(plainOpts())
		m.styles = stylesFor(&Options{})
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
		m = next.(model)
		m.input.Focus()
		return m
	}
	m := start(140)
	if m, _ = sendLine(t, m, "/plan open"); m.running || !strings.Contains(stripANSI(strings.Join(m.history, "")), "No plan written yet") {
		t.Errorf("without a plan: %s", stripANSI(strings.Join(m.history, "")))
	}
	m.lastPlan = "# Steps\n\n1. Read the parser\n2. Mend it"
	was := m.opts.Permission
	if m, _ = sendLine(t, m, "/plan open"); m.running || m.side.file == nil || m.opts.Permission != was {
		t.Fatalf("beside: running %v, %+v, %s", m.running, m.side.file, m.opts.Permission)
	}
	if v := stripANSI(m.View()); !strings.Contains(v, "2. Mend it") || !strings.Contains(v, "Plan") {
		t.Error(v)
	}
	if next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc}); next.(model).side.file != nil {
		t.Error("Esc does not close it")
	}

	t.Setenv("VISUAL", "true")
	m = start(80)
	m.lastPlan = "1. Read"
	m, cmd := sendLine(t, m, "/plan open")
	if m.side.file != nil || m.running || cmd == nil || m.opts.Permission != core.PermPlan {
		t.Errorf("in the editor: %+v, %v, %s", m.side.file, cmd == nil, m.opts.Permission)
	}
	next, _ := m.Update(lastPlanMsg{was: "1. Read", text: "1. Read\n2. Write"})
	m = next.(model)
	if !strings.HasSuffix(m.composedInput(), "1. Read\n2. Write") || m.lastPlan != "1. Read\n2. Write" {
		t.Errorf("edited: %q, %q", m.composedInput(), m.lastPlan)
	}
	next, _ = m.Update(lastPlanMsg{was: "1. Read\n2. Write", text: "3."})
	if m = next.(model); strings.Contains(m.composedInput(), "3.") {
		t.Errorf("over what was typed: %q", m.composedInput())
	}
}
