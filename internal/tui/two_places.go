package tui

// A conversation open in two places (card #196). The notification stream
// says which session this terminal shows, and the server answers with how
// many other terminals show it. The line above the prompt says so for as
// long as it lasts, since neither terminal draws what the other one does.

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
)

// viewersGoneAfter is how long the others must stay away before the notice
// goes: a terminal that reconnects takes 2 s.
const viewersGoneAfter = 4 * time.Second

const noLongerOpen = "No longer open in another terminal"

// viewersGoneMsg ends the notice, unless somebody came back (gen moved on).
type viewersGoneMsg struct{ gen int }

// notifyRetryMsg opens a stream that could not be opened once more.
type notifyRetryMsg struct{}

// shownSession is the conversation on screen: the one opened from the agents
// hub, or the main one.
func (m *model) shownSession() string {
	if e := m.viewedEntry(); e != nil && e.HubSession {
		return e.SessionID
	}
	return m.sessionID
}

// followShown opens the stream anew when another session is on screen. The
// old one is closed when the new one is open, so no change is missed.
func (m *model) followShown() tea.Cmd {
	s := m.shownSession()
	if m.notes == nil || m.opts.Client == nil || s == m.notesFor {
		return nil
	}
	m.notesFor = s
	m.setOthers(0)
	return m.dialNotes()
}

func (m *model) setOthers(n int) {
	m.others = n
	m.othersGen++
	if n > 0 && m.toast == noLongerOpen {
		m.toast = ""
	}
}

// applyViewers takes the server's count of the other terminals.
func (m *model) applyViewers(n client.Notification) tea.Cmd {
	if n.SessionID != m.shownSession() {
		return nil
	}
	if n.Others > 0 {
		m.setOthers(n.Others)
		return nil
	}
	if m.others == 0 {
		return nil
	}
	m.othersGen++
	gen := m.othersGen
	return tea.Tick(viewersGoneAfter, func(time.Time) tea.Msg { return viewersGoneMsg{gen: gen} })
}

func (m *model) applyViewersGone(msg viewersGoneMsg) {
	if msg.gen != m.othersGen {
		return
	}
	m.setOthers(0)
	m.toast, m.toastUntil = noLongerOpen, time.Now().Add(6*time.Second)
}

// othersNotice is the line's text, "" when no other terminal has the
// conversation open.
func (m *model) othersNotice(width int) string {
	if m.others == 0 {
		return ""
	}
	where, who := "another terminal", "the two"
	if m.others > 1 {
		where, who = fmt.Sprintf("%d other terminals", m.others), "they"
	}
	text := "This conversation is open in " + where + " too; " + who + " can't see each other's work"
	if ansi.StringWidth(text) >= width {
		text = "Open in " + where + " too"
	}
	return ansi.Truncate(text, max(1, width-1), "…")
}
