package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// A session opened from the agents hub keeps its own permission mode: the
// footer shows it, shift+tab changes it on that session, and follow-ups run
// with it. The main conversation's mode is put back when the view closes.

// viewPermissionMsg carries a viewed session's permission mode.
type viewPermissionMsg struct {
	sessionID string
	mode      core.PermissionMode
}

// loadViewPermission saves the main conversation's mode (once per view) and
// reads the session's mode from the daemon.
func (m *model) loadViewPermission(sessionID string) tea.Cmd {
	if !m.viewPermSet {
		m.viewPermSaved, m.viewPermSet = m.opts.Permission, true
	}
	c := m.opts.Client
	if c == nil || sessionID == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		sess, err := c.GetSession(ctx, sessionID)
		if err != nil || sess == nil {
			return nil
		}
		return viewPermissionMsg{sessionID: sessionID, mode: sess.PermissionMode}
	}
}

// applyViewPermission adopts the viewed session's mode, when it is still
// the session on screen and the settings allow that mode.
func (m *model) applyViewPermission(msg viewPermissionMsg) {
	if msg.mode == "" || msg.sessionID != m.viewedSessionID() {
		return
	}
	if msg.mode == core.PermBypass && !m.opts.AllowBypass {
		return
	}
	m.opts.Permission = msg.mode
}

// restoreMainPermission puts back the main conversation's mode on leaving a
// viewed session.
func (m *model) restoreMainPermission() {
	if m.viewPermSet {
		m.opts.Permission, m.viewPermSet = m.viewPermSaved, false
	}
}
