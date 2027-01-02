package tui

// A conversation that goes back to an earlier message in another place, the
// browser or another terminal, while it is open here (card #533): it is drawn
// anew, or the screen would show what the model does not know any more.

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
)

// wentBackMsg is the conversation as it is since it went back elsewhere.
type wentBackMsg struct {
	session string
	entries []map[string]any
	err     error
}

// noteWentBack takes the server's word that a conversation went back.
func (m *model) noteWentBack(n *client.Notification) {
	if n.State == "rewound" && n.SessionID != "" && n.SessionID == m.sessionID && n.By != m.clientID {
		m.aside.wentBack = true
	}
}

// readWentBack reads the conversation again, once no turn runs here.
func (m *model) readWentBack() tea.Cmd {
	if !m.aside.wentBack || m.running || m.opts.Client == nil {
		return nil
	}
	m.aside.wentBack = false
	c, session := m.opts.Client, m.sessionID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		entries, _, err := transcriptPrompts(ctx, c, session)
		return wentBackMsg{session: session, entries: entries, err: err}
	}
}

// drawWentBack draws it. What stands in the input line stays.
func (m *model) drawWentBack(msg wentBackMsg) {
	switch {
	case msg.session != m.sessionID:
		return // another conversation is open by now
	case m.running:
		m.aside.wentBack = true // a turn began meanwhile: when it is over
		return
	case msg.err != nil:
		m.history = append(m.history, m.styles.red.Render(ansi.Wrap(i18n.T("This conversation went back to an earlier message in another place.")+i18n.T(" The conversation could not be drawn again; /resume opens it."), flowWidth, "/"))+"\n\n")
		return
	}
	// A list of messages to go back to is out of date, and a turn that waits for
	// a limit to end may be one of those that are gone.
	m.rewound, m.rewindPanel, m.aside.limits.wait = rewindTarget{}, nil, nil
	m.drawAnew(msg.entries)
	m.history = append(m.history, m.styles.dim.Render(ansi.Wrap(i18n.T("This conversation went back to an earlier message in another place. What came after it is not in the conversation any more."), flowWidth, "/"))+"\n\n")
}

// drawAnew draws a conversation that lost its last messages.
func (m *model) drawAnew(entries []map[string]any) {
	m.side.stale = true // files may be restored
	m.answers, m.ctxUsed, m.ctxPercent = nil, 0, 0
	m.answered = nil // how much of the cache the shorter one keeps is not known
	m.history, m.scroll = []string{headerMarker}, 0
	m.focusResumed(entries)
	if len(entries) > 0 {
		m.history = append(m.history, renderTranscriptEntries(&m.opts, m.styles, entries, flowWidth, "/"))
	}
}
