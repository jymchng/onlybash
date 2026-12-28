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

// viewPermissionMsg carries the permission mode of the session on screen.
type viewPermissionMsg struct {
	sessionID string
	mode      core.PermissionMode
	gen       int
	title     string // the session's, generated when auto is set
	auto      bool
}

// loadViewPermission saves the main conversation's mode (once per view) and
// reads the session's mode from the daemon.
func (m *model) loadViewPermission(sessionID string) tea.Cmd {
	if !m.viewPermSet {
		m.viewPermSaved, m.viewPermSet = m.opts.Permission, true
	}
	m.permGen++
	return m.refreshPermission()
}

// permissionSession is the session whose mode the footer shows and shift+tab
// changes.
func (m *model) permissionSession() string {
	return firstNonEmptyStr(m.viewedSessionID(), m.sessionID)
}

// refreshPermission reads the mode the session on screen runs with: another
// terminal, or a turn it did not start, may have changed it.
func (m *model) refreshPermission() tea.Cmd {
	c, id, gen := m.opts.Client, m.permissionSession(), m.permGen
	if c == nil || id == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		sess, err := c.GetSession(ctx, id)
		if err != nil || sess == nil {
			return nil
		}
		return viewPermissionMsg{sessionID: id, mode: sess.PermissionMode, gen: gen, title: sess.Title, auto: sess.TitleAuto}
	}
}

// applyViewPermission adopts the session's mode, when it is still the
// session on screen and nothing was changed here since it was read.
func (m *model) applyViewPermission(msg viewPermissionMsg) {
	if msg.sessionID == m.sessionID {
		m.titled(msg.title, msg.auto)
	}
	if msg.mode == "" || msg.sessionID != m.permissionSession() || msg.gen != m.permGen || len(m.permOut) > 0 {
		return
	}
	if msg.mode == core.PermBypass && !m.opts.AllowBypass || msg.mode == core.PermAuto && m.opts.NoAuto {
		msg.mode = core.PermManual // what the settings make of it
	}
	m.opts.Permission = msg.mode
}

// permissionPush is a mode chosen here for a session.
type permissionPush struct {
	sessionID string
	mode      core.PermissionMode
}

type permissionPushedMsg struct{ err error }

// choosePermission changes the mode of the session on screen.
func (m *model) choosePermission(mode core.PermissionMode) tea.Cmd {
	if len(m.permOut) == 0 {
		m.permWas = m.opts.Permission
	}
	m.opts.DontAskPlan = mode == core.PermPlan && (m.opts.Permission == core.PermDontAsk || m.opts.Permission == core.PermPlan && m.opts.DontAskPlan)
	m.opts.Permission = mode
	return m.pushPermission()
}

// pushPermission tells the server the session's new permission mode, so a
// running turn follows it at its next tool call. One change is sent at a
// time: two on their way together could arrive in the other order.
func (m *model) pushPermission() tea.Cmd {
	m.permGen++
	p := permissionPush{sessionID: m.permissionSession(), mode: m.opts.Permission}
	if m.opts.Client == nil || p.sessionID == "" {
		return nil
	}
	if n := len(m.permOut); n > 1 && m.permOut[n-1].sessionID == p.sessionID {
		m.permOut[n-1] = p
		return nil
	}
	m.permOut = append(m.permOut, p)
	if len(m.permOut) > 1 {
		return nil
	}
	return m.sendPermission()
}

func (m *model) sendPermission() tea.Cmd {
	c, p := m.opts.Client, m.permOut[0]
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return permissionPushedMsg{err: c.SetPermissionMode(ctx, p.sessionID, string(p.mode))}
	}
}

// permissionPushed sends the next change, or, when one failed, shows the mode
// that applies.
func (m *model) permissionPushed(msg permissionPushedMsg) tea.Cmd {
	var sent permissionPush
	if len(m.permOut) > 0 {
		sent = m.permOut[0]
		m.permOut = append([]permissionPush(nil), m.permOut[1:]...)
	}
	if msg.err != nil {
		m.history = append(m.history, m.errorLine("Could not change the permission mode. "+m.errText(msg.err, "")))
	}
	if msg.err == nil {
		m.permWas = sent.mode
	}
	if len(m.permOut) > 0 {
		return m.sendPermission()
	}
	if msg.err != nil {
		if sent.sessionID == m.permissionSession() && m.permWas != "" {
			m.opts.Permission = m.permWas // it still applies
		}
		return m.refreshPermission()
	}
	return nil
}

// restoreMainPermission puts back the main conversation's mode on leaving a
// viewed session.
func (m *model) restoreMainPermission() {
	if m.viewPermSet {
		m.opts.Permission, m.viewPermSet = m.viewPermSaved, false
		m.permGen++
	}
}
