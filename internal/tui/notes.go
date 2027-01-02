package tui

// Push change notifications (PRD-002).
//
// GET /v1/events/stream sends lightweight task/session change notices. The
// TUI subscribes once and refreshes only what is visible when a relevant
// notice arrives, debounced so a burst of events (tool deltas, state
// transitions) costs one refresh. Servers without the endpoint (404) keep
// the legacy polling loops; on the push path the old 1.2s agent / 2s inbox
// polls are replaced by a slow 15s reconciliation poll and 30s inbox check.

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// notifyReconnectMsg retries opening the notification stream.
type notifyReconnectMsg struct{}

// notifyDebounceMsg carries the coalesced refresh triggered by one or more
// notifications.
type notifyDebounceMsg struct{}

// handleNote records a change notice and schedules a debounced refresh.
func (m *model) handleNote(n client.Notification) tea.Cmd {
	switch n.Type {
	case "daemon.handover": // PRD-052
		return m.handleHandoverNote(n)
	case "session.notice":
		return m.fetchNotice(n)
	case "team.tasks":
		if n.SessionID == m.sessionID {
			return m.loadTeamTasks()
		}
		return nil
	case "goal.checked":
		if n.SessionID == m.sessionID && n.Goal != nil {
			n.Goal["kept"] = true
			m.goalCheckedEvent(&core.Event{Type: n.Type, Data: n.Goal})
			if !m.running { // else below the answer
				m.showGoalLast()
			}
		}
		return nil
	case "schedule.changed":
		return m.loadReminders()
	case "session.viewers":
		return m.applyViewers(n)
	case "task.changed", "session.changed":
		if n.Type == "session.changed" && n.SessionID == m.permissionSession() {
			m.notePerm = true // perhaps its mode, changed in another terminal
		}
		m.noteWentBack(&n)
		if m.noteDirtyTasks {
			m.noteDirtyTasks = false
			m.noteDirtySessions = true
		}
		// Anything that can show a task or session is now stale.
		m.notePending = true
		m.noteDirtyTasks = true
		m.noteDirtySessions = true
	default:
		return nil
	}
	if m.noteDebounceArmed {
		return nil
	}
	m.noteDebounceArmed = true
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return notifyDebounceMsg{} })
}

// applyDebouncedNote refreshes visible surfaces if notifications dirtied
// them; it also re-opens the stream if it dropped.
func (m *model) applyDebouncedNote() tea.Cmd {
	m.noteDebounceArmed = false
	dirty := m.notePending
	m.notePending = false
	var cmds []tea.Cmd
	if m.notes == nil && !m.notesOff && m.opts.Client != nil {
		cmds = append(cmds, m.openNotes())
	}
	if m.notePerm {
		m.notePerm = false
		cmds = append(cmds, m.refreshPermission())
	}
	if !dirty {
		return tea.Batch(cmds...)
	}
	cmds = append(cmds, m.readWentBack())
	if !m.running {
		// A task that changed may be a message another agent sent to this
		// session (send_message, its control socket): show it at once.
		cmds = append(cmds, m.checkInbox())
	}
	if m.running || m.needsPolling() {
		cmds = append(cmds, m.loadSubagents())
		if e := m.viewedEntry(); e != nil {
			cmds = append(cmds, m.loadView())
		}
	}
	if m.overlay != nil {
		// The hub refreshes only while it is on screen.
		cmds = append(cmds, m.loadHub(true))
	}
	return tea.Batch(cmds...)
}

// scheduleInboxSlow keeps a 30s safety check of the inbox while the push
// stream is active (the 2s poll runs only on the fallback path).
func scheduleInboxSlow() tea.Cmd {
	return tea.Tick(30*time.Second, func(time.Time) tea.Msg { return inboxTickMsg{} })
}

func (m *model) scheduleInboxSlow() tea.Cmd { return scheduleInboxSlow() }

// stopNotesWhenIdle closes the notification stream when nothing can change,
// so an idle TUI holds no open request; ensurePolling reopens it when work
// starts again.
func (m *model) stopNotesWhenIdle() tea.Cmd {
	s := m.notes
	if s == nil {
		return nil
	}
	m.notes = nil
	m.notesOff = false
	return func() tea.Msg {
		s.Close()
		return nil
	}
}

// startNotes opens the stream when work resumes and the server supports push.
func (m *model) startNotes() tea.Cmd {
	if m.notes != nil || m.notesOff || m.opts.Client == nil {
		return nil
	}
	return m.openNotes()
}
