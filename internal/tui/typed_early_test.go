package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestEarlyLine(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"hi\n":       "hi",
		"hi\n\n":     "hi",
		"":           "-",
		"hi":         "-",
		"\n":         "-", // nothing to send
		"one\ntwo":   "-",
		"one\ntwo\n": "-", // perhaps a paste: not sent line by line
		"hi\r":       "-",
		"\x1b[A":     "-",
		"hi\nmore":   "-",
		// The terminal's answer and its focus report come right behind.
		"hi\n\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[I": "hi\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[I",
		"hi\n\x1b[Ione\n": "-",
	} {
		line, rest, ok := earlyLine([]byte(in))
		if got := string(line) + string(rest); ok != (want != "-") || ok && got != want {
			t.Errorf("%q: %q, %v, want %q", in, got, ok, want)
		}
	}
}

// The Enter behind an early line sends a prompt and answers nothing.
func TestEarlyEnterAnswersNothing(t *testing.T) {
	t.Parallel()
	ctrlJ := tea.KeyMsg{Type: tea.KeyCtrlJ}
	for name, c := range map[string]struct {
		open func(m *model)
		want tea.KeyType
	}{
		"the prompt":  {func(*model) {}, tea.KeyEnter},
		"a question":  {func(m *model) { m.question = &questionSheet{} }, tea.KeyCtrlJ},
		"a y/n":       {func(m *model) { m.confirmRestart = true }, tea.KeyCtrlJ},
		"a panel":     {func(m *model) { m.resumePanel = &ResumePicker{} }, tea.KeyCtrlJ},
		"the hub":     {func(m *model) { m.overlay = &overlayState{} }, tea.KeyCtrlJ},
		"model costs": {func(m *model) { m.switchAsk = &switchAsk{} }, tea.KeyCtrlJ},
	} {
		m := newModel(plainOpts())
		c.open(&m)
		for _, p := range []tea.Model{asProgram(&m), &readerModel{m: &m}} {
			var e earlyKeys
			e.enter.Store(true)
			if got := e.enterFor(p, keyRunes("y")).(tea.KeyMsg); got.Type != tea.KeyRunes {
				t.Errorf("%s: a letter became %v", name, got)
			}
			if got := e.enterFor(p, ctrlJ).(tea.KeyMsg); got.Type != c.want {
				t.Errorf("%s: the early Enter is %v", name, got)
			}
			if got := e.enterFor(p, ctrlJ).(tea.KeyMsg); got.Type != tea.KeyCtrlJ {
				t.Errorf("%s: a later Ctrl+J is %v", name, got)
			}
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
