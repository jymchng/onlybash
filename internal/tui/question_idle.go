package tui

// askUserQuestionTimeout: a question of the model that nobody answers closes,
// and the turn goes on with what was selected. Any key starts the time again,
// and while the terminal says that its window has the focus it stands still.

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// idleShown is how long before the end the dialog counts down.
const idleShown = 20 * time.Second

//go:noinline
func questionLimit(o *Options) time.Duration {
	d, _ := time.ParseDuration(o.screen().AskUserQuestionTimeout)
	if d != time.Minute && d != 5*time.Minute && d != 10*time.Minute {
		return 0
	}
	return d
}

// questionIdle is the limit for these questions: permissions, plans and what
// an MCP server asks have none, and neither has a screen reader.
func (m *model) questionIdle(qs []core.Question) time.Duration {
	if m.opts.ScreenReader != "" || qs[0].Kind != "" {
		return 0
	}
	return questionLimit(&m.opts)
}

// ticks says that a clock runs for the question.
func (s *questionSheet) ticks() bool { return s.counting() || s != nil && s.idle > 0 }

// leaveQuestion answers for a person who is away, when it is time.
func (m *model) leaveQuestion() tea.Cmd {
	s := m.question
	if s == nil || s.idle == 0 {
		return nil
	}
	if m.notify.focus == focusHere {
		s.wait()
	}
	if time.Since(s.idleSince) < s.idle {
		return nil
	}
	s.away = true
	m.history = append(m.history, m.styles.dim.Render(i18n.F("Nobody answered for %s: OnlyBash goes on with what was selected", m.opts.screen().AskUserQuestionTimeout))+"\n")
	return m.submitAnswers()
}

// wait starts the time again: the person is there.
//
//go:noinline
func (s *questionSheet) wait() {
	if s != nil {
		s.idleSince = time.Now()
	}
}
