package tui

import (
	"context"
	"io"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// stopFromHub is the reply /stop in the hub: the session is stopped, and gets
// no message, as in Claude Code. Its conversation is kept.
func (m *model) stopFromHub(h *hubSession) tea.Cmd {
	c := m.opts.Client
	switch {
	case h.Current:
		m.hubPreferences = m.overlay.hubPreferences
		m.overlay = nil
		m.viewMain()
		return m.stopCommand()
	case c == nil || h.SessionID == "":
		return nil
	case h.Host != "":
		if h.TaskID == "" || h.State.Terminal() {
			return nil
		}
		return m.stopRemoteTask(h.Host, strings.TrimPrefix(h.TaskID, h.Host+":"))
	}
	id := h.SessionID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		s, err := c.GetSession(ctx, id)
		if err == nil {
			err = StopSession(ctx, c, s, io.Discard)
		}
		if err != nil {
			return agentActionMsg{key: id, what: "stop", err: err}
		}
		return hubRefreshMsg{}
	}
}
