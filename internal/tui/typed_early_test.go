package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestEarlyEnter(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":           "",
		"hi":         "hi",
		"hi\n":       "hi\r",
		"hi\n\n":     "hi\r",
		"\n":         "\n", // nothing to send
		"one\ntwo":   "one\ntwo",
		"one\ntwo\n": "one\ntwo\n", // perhaps a paste: not sent line by line
		"hi\r":       "hi\r",
		"\x1b[A":     "\x1b[A",
	} {
		if got := string(earlyEnter([]byte(in))); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

// A new line in the draft deletes nothing, so none is read out.
func TestScreenReaderNewLineIsNoDeletion(t *testing.T) {
	t.Parallel()
	s := newReaderSession(t, nil)
	s.typeText("one two")
	s.send(tea.KeyMsg{Type: tea.KeyCtrlJ})
	if got := s.fresh(); strings.Contains(got, "deleted") || !strings.Contains(got, "line 2 of 2") {
		t.Errorf("Ctrl+J wrote %q", got)
	}
	s.typeText("three")
	s.send(tea.KeyMsg{Type: tea.KeyCtrlU})
	if got := s.fresh(); !strings.Contains(got, "deleted: three") {
		t.Errorf("Ctrl+U wrote %q", got)
	}
}
