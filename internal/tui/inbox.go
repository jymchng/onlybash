package tui

// The inbox: another agent's send_message to this session starts a task
// here on the server (when this session is idle). The TUI notices it, shows
// the message, and streams the turn as if it had started it.

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

const inboxPollEvery = 2 * time.Second

type inboxTickMsg struct{}

type inboxMsg struct{ task *core.Task }

func scheduleInbox() tea.Cmd {
	return tea.Tick(inboxPollEvery, func(time.Time) tea.Msg { return inboxTickMsg{} })
}

// checkInbox looks for a running task in this session that a message
// started.
func (m model) checkInbox() tea.Cmd {
	c, sid := m.opts.Client, m.sessionID
	if c == nil || sid == "" || m.running {
		return nil
	}
	known := make(map[string]bool, len(m.rootTasks))
	for _, id := range m.rootTasks {
		known[id] = true
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		tasks, err := c.ListTasks(ctx, map[string]string{"session_id": sid, "slim": "true"})
		if err != nil {
			return nil
		}
		for _, t := range tasks {
			if !known[t.ID] && !t.State.Terminal() && t.Metadata["message_from"] != "" {
				return inboxMsg{task: t}
			}
		}
		return nil
	}
}

// applyInbox shows an incoming message and follows the turn it started.
func (m *model) applyInbox(t *core.Task) tea.Cmd {
	if m.running || m.question != nil {
		return nil
	}
	for _, id := range m.rootTasks {
		if id == t.ID {
			return nil
		}
	}
	m.addPrompt(t.Input)
	m.startTurn()
	m.autoTurn = true
	m.taskID = t.ID
	m.rootTasks = append(m.rootTasks, t.ID)
	return tea.Batch(m.openStream(t.ID), m.ensurePolling())
}
