package tui

// The reminders of the conversation on screen (card P13): the footer says
// when the next one comes, and Esc on an empty prompt ends a /loop that sets
// its own pace.

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/skills"
)

// reminderState is about one session.
type reminderState struct {
	_       [0]func()
	session string
	next    time.Time // zero: none
	at      string    // next, as the footer shows it
	wake    string    // the schedule that goes on with a /loop
	watch   bool      // or with a watch of /ship or /steward
	list    []*core.ScheduleView
}

// loadReminders reads them again, when the notifications say that a schedule
// changed or another conversation is on screen.
func (m *model) loadReminders() tea.Cmd {
	c, session := m.opts.Client, m.shownSession()
	if c == nil || session == "" {
		m.reminders = nil
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		list, err := c.ListSchedules(ctx)
		if err != nil {
			return nil // a shared server has none
		}
		r := &reminderState{session: session}
		for _, s := range list {
			if s.Reminder == "" || s.SessionID != session || s.Status == core.ScheduleEnded {
				continue
			}
			r.list = append(r.list, s)
			if s.NextAt == nil || s.Status != core.ScheduleActive {
				continue
			}
			if r.next.IsZero() || s.NextAt.Before(r.next) {
				r.next = *s.NextAt
			}
			if s.Reminder == core.ReminderWake {
				r.wake, r.watch = s.ID, strings.HasPrefix(s.Prompt, skills.WatchPrompt)
			}
		}
		return r
	}
}

func (m *model) setReminders(r *reminderState) {
	if !r.next.IsZero() {
		r.at = m.opts.clock(r.next)
	}
	m.reminders = r
}

// nextReminder is the footer's part, "" without one.
func (m *model) nextReminder() string {
	if m.reminders == nil || m.reminders.next.IsZero() || m.reminders.session != m.shownSession() {
		return ""
	}
	name := i18n.T("reminder ")
	if m.reminders.wake != "" {
		name = i18n.T("loop ")
	}
	if m.reminders.watch {
		name = i18n.T("watch ")
	}
	return name + m.reminders.at
}

// endLoop cancels the wake a /loop waits for; done is false when none does.
func (m *model) endLoop() (cmd tea.Cmd, done bool) {
	r, c := m.reminders, m.opts.Client
	if r == nil || r.wake == "" || c == nil || r.session != m.shownSession() || m.hasDraft() {
		return nil, false
	}
	id, watch := r.wake, r.watch
	m.reminders = nil // until it is read again
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return loopEndedMsg{err: c.DeleteSchedule(ctx, id), watch: watch}
	}, true
}

type loopEndedMsg struct {
	err   error
	watch bool
}

func (m *model) loopEnded(msg loopEndedMsg) tea.Cmd {
	text := "  " + i18n.T("Pending wakeup cancelled")
	if msg.watch {
		text = "  " + i18n.T("Stopped watching the pull request because the watch was cancelled. To watch it again, type /steward")
	}
	if msg.err != nil {
		text = "  " + i18n.T("The loop goes on. ") + m.errText(msg.err, "")
	}
	m.history = append(m.history, m.styles.dim.Render(text)+"\n\n")
	return m.loadReminders()
}
