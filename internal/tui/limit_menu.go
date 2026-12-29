package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// limitCommand is /rate-limit-options: the ways to go on after a rate limit
// stopped the turn.
func (m *model) limitCommand() tea.Cmd {
	const command = "/rate-limit-options"
	l, now := &m.aside.limits, time.Now()
	last := l.last
	if last != nil && (last.turn != m.turn || last.session != "" && last.session != m.sessionID || !last.ends.After(now)) {
		last = nil
	}
	switch {
	case m.running:
		m.sessionReply(command, i18n.T("A turn is running. This is for one that a rate limit has stopped."), false)
		return nil
	case last == nil:
		m.sessionReply(command, i18n.T("No rate limit with a known end has stopped this conversation's last turn."), false)
		return nil
	}
	at := m.opts.clock(last.ends)
	waitHere, stop, other := i18n.F("Wait here, then continue automatically at %s", at), i18n.T("Don't continue automatically"), i18n.T("Choose another model")
	first := core.QuestionOption{Label: waitHere, Description: i18n.T("Leave this window open. Permissions still ask")}
	if m.limitWaiting() != nil {
		first = core.QuestionOption{Label: stop, Description: i18n.T("The wait ends. Send a message to go on")}
	}
	m.openMenu("Rate limit", i18n.F("The rate limit ends at %s. How do you want to go on?", at), []core.QuestionOption{
		first, {Label: other, Description: i18n.T("Opens /model. Then send a message to go on")},
	}, func(m *model, answer string) tea.Cmd {
		switch answer {
		case waitHere:
			w, l := *last, &m.aside.limits
			w.seen, w.picked, w.asks = time.Now().Round(0), true, false
			l.wait, l.left, l.runs = &w, time.Time{}, 0
			return l.wait.tick(time.Now())
		case stop:
			m.endLimitWait()
		case other:
			return m.openModelPicker()
		}
		return nil
	})
	return nil
}
