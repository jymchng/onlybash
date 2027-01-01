package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// A stashed draft is back after whatever is sent in its place.
func TestStashedDraftComesBack(t *testing.T) {
	stash, enter := tea.KeyMsg{Type: tea.KeyCtrlS}, keyMsg("enter")
	for _, running := range []bool{false, true} {
		for _, sent := range []string{"a message", "/goal", "!echo hi"} {
			r := newShellRun(t)
			m := r.m
			m.running = running
			m = update(t, m, keyMsg("the draft"), tea.KeyMsg{Type: tea.KeyLeft}, stash)
			if m.input.Value() != "" {
				t.Fatal(m.View())
			}
			// An Enter that sends nothing leaves it where it is.
			if m = update(t, m, enter); m.input.Value() != "" || m.stashedDraft == nil {
				t.Fatalf("%q", m.input.Value())
			}
			if strings.HasPrefix(sent, "!") {
				m = update(t, m, keyMsg("!"), keyMsg(sent[1:]))
			} else {
				m = update(t, m, keyMsg(sent))
			}
			m = update(t, m, enter)
			if m.input.Value() != "the draft" || m.input.Position() != len("the draf") || m.stashedDraft != nil || m.shellMode {
				t.Errorf("running %v, after %q: %q", running, sent, m.input.Value())
			}
			if !strings.Contains(m.notesLine(100), "draft restored") {
				t.Errorf("%q", m.notesLine(100))
			}
			if m.shellCancel != nil {
				m.shellCancel()
			}
		}
	}
	// A shell line does not: the next text would run.
	m := newShellRun(t).m
	m = update(t, m, keyMsg("!"), keyMsg("make"), stash, keyMsg("a message"), enter)
	if m.shellMode || m.input.Value() != "" || !m.stashedShell || m.stashedDraft == nil {
		t.Errorf("%v %q", m.shellMode, m.input.Value())
	}
	if m = update(t, m, stash); !m.shellMode || m.input.Value() != "make" {
		t.Errorf("%v %q", m.shellMode, m.input.Value())
	}
	// Nor does a command, for the same reason.
	m = newShellRun(t).m
	m = update(t, m, keyMsg("/goal x"), stash, keyMsg("a message"), enter)
	if m.input.Value() != "" || m.stashedDraft == nil {
		t.Errorf("%q", m.input.Value())
	}
	if m = update(t, m, stash); m.input.Value() != "/goal x" {
		t.Errorf("%q", m.input.Value())
	}
	// Lines pasted by a terminal that does not mark a paste do not mix with it.
	m = newShellRun(t).m
	m.running = false
	m = update(t, m, keyMsg("the draft"), stash, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("one\ntwo")})
	if strings.Contains(strings.Join(m.queued, "|"), "draft") || m.stashedDraft == nil {
		t.Errorf("%q %q", m.queued, m.input.Value())
	}
}
