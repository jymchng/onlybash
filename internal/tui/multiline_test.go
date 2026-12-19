package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func keys(t *testing.T, m model, ks ...tea.KeyType) model {
	t.Helper()
	for _, k := range ks {
		m = feed(t, m, tea.KeyMsg{Type: k})
	}
	return m
}

func typed(t *testing.T, m model, s string) model {
	t.Helper()
	return feed(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

// The same keys sent to Claude Code 2.1.353
// (research/claude-code-agent-ux/screenshots/multiline-2.1.353.txt) give the
// same prompt.
func TestMultilinePromptEditsLikeClaudeCode(t *testing.T) {
	m := feed(t, newModel(plainOpts()), pasteMsg("Ctrl+C on a prompt\n    exit. Claude"))
	for range 18 { // the 16-char second line, its line break, and "t"
		m = keys(t, m, tea.KeyBackspace)
	}
	if got := m.composedInput(); got != "Ctrl+C on a promp" {
		t.Fatalf("after backspaces: %q", got)
	}
	m = typed(t, m, "Z")
	m = keys(t, m, tea.KeyCtrlJ)
	m = typed(t, m, "after ctrl-j")
	if got := m.composedInput(); got != "Ctrl+C on a prompZ\nafter ctrl-j" {
		t.Fatalf("after ctrl+j: %q", got)
	}
	m = keys(t, m, tea.KeyUp)
	m = typed(t, m, "U")
	m = keys(t, m, tea.KeyDown)
	m = typed(t, m, "D")
	m = keys(t, m, tea.KeyHome, tea.KeyLeft)
	m = typed(t, m, "L")
	if got := m.composedInput(); got != "Ctrl+C on a UprompZL\nafter ctrl-jD" {
		t.Fatalf("after moves: %q", got)
	}
	m = keys(t, m, tea.KeyRight)
	m = typed(t, m, "R")
	m = keys(t, m, tea.KeyLeft, tea.KeyLeft, tea.KeyDelete)
	if got := m.composedInput(); got != "Ctrl+C on a UprompZLRafter ctrl-jD" {
		t.Fatalf("→ to next line start, delete joins: %q", got)
	}
	view := m.View()
	if !strings.Contains(view, "Ctrl+C on a UprompZLRafter ctrl-jD") {
		t.Fatalf("view lacks the joined line:\n%s", view)
	}
}

func TestUpOnFirstLineRecallsHistory(t *testing.T) {
	m := newModel(plainOpts())
	m.inputHistory = []string{"older prompt"}
	m = feed(t, m, pasteMsg("one\ntwo"))
	m = keys(t, m, tea.KeyUp)
	if got := m.input.Value(); got != "one" {
		t.Fatalf("↑ from line 2 = %q, want line 1", got)
	}
	m = keys(t, m, tea.KeyUp)
	if got := m.composedInput(); got != "older prompt" {
		t.Fatalf("↑ on line 1 = %q, want history", got)
	}
	m = keys(t, m, tea.KeyDown)
	if got := m.composedInput(); got != "one\ntwo" {
		t.Fatalf("↓ back = %q, want the draft", got)
	}
}

func TestRowsBelowAreSentAndRendered(t *testing.T) {
	m := feed(t, newModel(plainOpts()), pasteMsg("first\nsecond\nthird"))
	m = keys(t, m, tea.KeyUp, tea.KeyUp)
	m = typed(t, m, "!")
	v := m.View()
	for _, want := range []string{"first!", "second", "third"} {
		if !strings.Contains(v, want) {
			t.Fatalf("view lacks %q:\n%s", want, v)
		}
	}
	if strings.Index(v, "first!") > strings.Index(v, "third") {
		t.Fatal("rows out of order")
	}
	m = keys(t, m, tea.KeyEnter)
	if !m.running || !strings.Contains(strings.Join(m.history, ""), "third") {
		t.Fatalf("Enter did not send all lines: %q", m.history)
	}
}
