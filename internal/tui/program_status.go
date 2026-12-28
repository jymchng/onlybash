package tui

// The Program Status Protocol (OSC 7501, revision 0.4: control-codes.page/
// proposals/osc-7501): the terminal is told whether the session works, waits
// for the person or is done, and shows it as it likes. Only a terminal that
// said that it knows the protocol gets it, and then the title has no sign.

import (
	"io"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

const (
	statusPrefix = "\x1b]7501;"
	statusQuery  = statusPrefix + "?\x1b\\"
	statusClear  = statusPrefix + "state=clear\x1b\\"
)

// statusKnownMsg says that the terminal knows the protocol.
type statusKnownMsg struct{}

// askStatus asks the terminal. The answer comes with the keys (escapeReader).
// Inside tmux it is tmux that answers, or not.
func (m *model) askStatus() tea.Cmd {
	out := m.opts.Out
	if m.tab == nil || m.tab.known == nil || m.opts.Plain || out == nil {
		return nil
	}
	known := m.tab.known
	return tea.Batch(func() tea.Msg {
		_, _ = io.WriteString(out, statusQuery)
		return nil
	}, func() tea.Msg {
		<-known
		return statusKnownMsg{}
	})
}

// programStatus is the state of the session in the protocol's words.
func (m *model) programStatus() string {
	switch q := m.question; {
	case q != nil:
		if len(q.questions) > 0 && (q.questions[0].Kind == core.QuestionPermission || q.questions[0].Kind == core.QuestionPlan) {
			return "blocked:kind=permission"
		}
		return "blocked:kind=question"
	case m.atWork():
		return "working"
	case !m.tab.worked, m.notify.turnEnd == turnStopped:
		return "idle"
	case m.notify.turnEnd == turnFailed:
		return "error"
	}
	return "done"
}

// showStatus tells the terminal when the state changed. It comes after
// showTitle, which notes that something ran.
func (m *model) showStatus() tea.Cmd {
	t := m.tab
	if t == nil || !t.protocol {
		return nil
	}
	state := m.programStatus()
	if state == t.state {
		return nil
	}
	t.state = state
	out := m.opts.Out
	return func() tea.Msg {
		_, _ = io.WriteString(out, statusPrefix+"state="+state+":app=onlybash\x1b\\")
		return nil
	}
}

// statusReply reads the terminal's answer. A later revision may say more
// after the question mark.
func statusReply(seq []byte) (value, ok bool) {
	return true, len(seq) > len(statusPrefix) && seq[len(statusPrefix)] == '?'
}
