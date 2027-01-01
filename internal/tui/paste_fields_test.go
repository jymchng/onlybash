package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// A paste of several lines, with tabs and the carriage returns that a terminal
// sends for the ends of lines, breaks the screen of no field, and none of its
// words is lost.
func TestPasteOfLinesIntoFields(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		open func(m *model)
		text func(m *model) string
		want string
	}{
		"model filter": {func(m *model) { m.picker = &modelPicker{} }, func(m *model) string { return m.picker.filter }, "one a two three"},
		"/skills":      {func(m *model) { m.skillsPanel = &skillsSheet{searching: true} }, func(m *model) string { return m.skillsPanel.query }, "one a two three"},
		"/permissions": {func(m *model) { m.openPermissions() }, func(m *model) string { return m.permPanel.search }, "one a two three"},
		"new rule":     {func(m *model) { m.openPermissions(); m.permPanel.form = &permForm{} }, func(m *model) string { return m.permPanel.form.input }, "one a two three"},
		"agents, find": {func(m *model) { m.overlay = &overlayState{searching: true} }, func(m *model) string { return m.overlay.query }, "one a two three"},
		"agents":       {func(m *model) { m.overlay = &overlayState{} }, func(m *model) string { return m.overlay.input }, "one\ta\ntwo\nthree\n"},
		"question": {func(m *model) {
			next, _ := m.handleEvent(questionEvent(q("Which one?", "Color", false, "Red", "Blue")))
			*m = *next
			m.question.cursor[0] = 2
		}, func(m *model) string { return m.question.other[0] }, "one\ta\ntwo\nthree\n"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newModel(plainOpts())
			m.width, m.height = 100, 40
			c.open(&m)
			_ = m.View()
			m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("one\ta\rtwo\r\nthree\r")})
			if got := c.text(&m); got != c.want {
				t.Errorf("it holds %q, want %q", got, c.want)
			}
			if view := m.View(); strings.ContainsAny(view, "\r\t") || !strings.Contains(view, "three") {
				t.Errorf("the screen:\n%q", view)
			}
		})
	}
}

// A long answer of a person's own leaves the question in view.
func TestLongOwnAnswerKeepsTheQuestion(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 80, 24
	next, _ := m.handleEvent(questionEvent(q("Which one?", "Color", false, "Red", "Blue")))
	m = *next
	m.question.cursor[0] = 2
	long := strings.Repeat("a line of a log\r", 60) + "the end"
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune(long)})
	if view := m.View(); !strings.Contains(view, "Which one?") || !strings.Contains(view, "the end█") {
		t.Errorf("the screen:\n%s", view)
	}
	if got := m.question.other[0]; got != strings.ReplaceAll(long, "\r", "\n") {
		t.Errorf("the answer has %d characters, not %d", len(got), len(long))
	}
}

// In screen reader mode too a paste answers no question and is not lost: it is
// the draft, also in the pause after the question opened.
func TestScreenReaderPasteAtAQuestion(t *testing.T) {
	t.Parallel()
	for name, pause := range map[string]time.Duration{"in the pause": time.Minute, "after it": 0} {
		t.Run(name, func(t *testing.T) {
			s := newReaderSession(t, nil)
			s.m.m.running, s.m.m.taskID = true, "tsk_1"
			s.send(nil)
			m := arriving(t, *s.m.m, "tsk_1")
			s.m.m = &m
			s.send(nil)
			s.fresh()
			s.m.m.question.pauseEnds = time.Now().Add(pause)
			next, _ := s.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("1 and more")})
			s.m = next.(*readerModel)
			if s.m.m.question == nil || s.m.m.composedInput() != "1 and more" {
				t.Errorf("the draft is %q", s.m.m.composedInput())
			}
			if said := s.fresh(); !strings.Contains(said, "1 and more") || !strings.Contains(said, "A question is waiting") {
				t.Errorf("it said %q", said)
			}
		})
	}
}
