package tui

// The inbox: another agent's send_message to this session starts a task
// here on the server (when this session is idle). The TUI notices it, shows
// the message, and streams the turn as if it had started it.

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

const inboxPollEvery = 2 * time.Second

type inboxTickMsg struct{}

type inboxMsg struct{ task *core.Task }

func scheduleInbox() tea.Cmd {
	return tea.Tick(inboxPollEvery, func(time.Time) tea.Msg { return inboxTickMsg{} })
}

// checkInbox looks for a task in this session that a message started: one
// still running, or one that ended since this terminal opened.
func (m *model) checkInbox() tea.Cmd {
	c, sid := m.opts.Client, m.sessionID
	if c == nil || sid == "" || m.running {
		return nil
	}
	known := make(map[string]bool, len(m.rootTasks))
	for _, id := range m.rootTasks {
		known[id] = true
	}
	since := m.convSince
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		tasks, err := c.ListTasks(ctx, map[string]string{"session_id": sid, "slim": "true"})
		if err != nil {
			return nil
		}
		for _, t := range tasks {
			// A turn a message started is shown while it runs, and also when
			// it ended between two polls (a quick answer): its stream
			// replays. Older ones (before this terminal opened) are history.
			if !known[t.ID] && (t.Metadata["message_from"] != "" || t.Metadata[core.MetaFromProgram] != "" || t.Metadata[core.MetaBrowser] != "" || t.Metadata[core.MetaWake] != "" || t.Metadata[core.MetaLate] != "" || t.Metadata[core.MetaWorkflowRunID] != "") && (!t.State.Terminal() || t.CreatedAt.After(since)) {
				return inboxMsg{task: t}
			}
		}
		return nil
	}
}

// applyInbox shows an incoming message and follows the turn it started.
func (m *model) applyInbox(t *core.Task) tea.Cmd {
	if m.running || m.question != nil || t.SessionID != "" && t.SessionID != m.sessionID {
		return nil
	}
	for _, id := range m.rootTasks {
		if id == t.ID {
			return nil
		}
	}
	if t.Metadata[core.MetaWorkflowRunID] == "" && !core.IsWakeInput(t.Input) {
		m.addPrompt(t.Input) // a phase task's header row stands for its prompt
	}
	m.startTurn()
	m.autoTurn = true
	m.taskID = t.ID
	m.rootTasks = append(m.rootTasks, t.ID)
	return tea.Batch(m.openStream(t.ID), m.ensurePolling())
}

// sessionNoticeMsg is a session.notice_delivered event read outside a stream.
type sessionNoticeMsg struct{ ev *core.Event }

// fetchNotice reads the notice n tells of. It came while nothing runs here,
// or in a turn whose stream may end before it.
func (m *model) fetchNotice(n client.Notification) tea.Cmd {
	c := m.opts.Client
	if c == nil || n.SessionID != m.sessionID || n.Seq <= 0 {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		events, err := c.Events(ctx, n.TaskID, n.Seq-1)
		if err != nil {
			return nil // the turn that reads it says it too
		}
		for _, ev := range events {
			if ev.Seq == n.Seq && ev.Type == "session.notice_delivered" {
				return sessionNoticeMsg{ev}
			}
		}
		return nil
	}
}

// showSessionNotice draws a notice once, from the stream or from fetchNotice.
func (m *model) showSessionNotice(ev *core.Event) {
	if m.sessionNotices == nil {
		m.sessionNotices = map[string]bool{}
	}
	key := fmt.Sprintf("%s:%d", ev.TaskID, ev.Seq)
	if ev.Seq > 0 && m.sessionNotices[key] {
		return
	}
	m.sessionNotices[key] = true
	m.addNotice(sessionNoticeRow(&m.opts, ev.Data))
}
