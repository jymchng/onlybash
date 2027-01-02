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
	flags     *viewedFlags // of one that the hub shows
	goal      *core.SessionGoal
}

// loadViewPermission saves the main conversation's mode (once per view) and
// reads the session's mode from the daemon.
func (m *model) loadViewPermission(sessionID string) tea.Cmd {
	if m.viewPermSaved == nil {
		mode := m.opts.Permission
		m.viewPermSaved = &mode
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
	c, id, gen, o, own := m.opts.Client, m.permissionSession(), m.permGen, m.opts, m.ownFlags()
	e := m.viewedEntry()
	hub := e != nil && m.findEntry(e.TaskID) < 0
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
		out := viewPermissionMsg{sessionID: id, mode: sess.PermissionMode, gen: gen, title: sess.Title, auto: sess.TitleAuto, goal: sess.Goal}
		if hub {
			if flags, err := keptBy(ctx, &o, c, id, own); err == nil && flags != nil { // else the prompt says why
				out.flags = &viewedFlags{id, flags}
			}
		}
		return out
	}
}

// applyViewPermission adopts the session's mode, when it is still the
// session on screen and nothing was changed here since it was read.
func (m *model) applyViewPermission(msg viewPermissionMsg) {
	if msg.sessionID == m.sessionID {
		m.titled(msg.title, msg.auto)
		if m.goal == nil { // the server may have paused or ended it
			m.applyRemoteGoal(goalRemoteMsg{session: msg.sessionID, goal: msg.goal})
		}
	}
	if e := m.openedSession(); e != nil && e.SessionID == msg.sessionID && msg.gen == m.permGen && msg.title != "" {
		e.Title = msg.title
	}
	if f := msg.flags; f != nil && f.session == m.permissionSession() {
		if note := KeptNote(f.flags, m.ownFlags()); note != "" && (m.opts.kept().viewed == nil || m.opts.kept().viewed.session != f.session) {
			m.toast, m.toastUntil = note, time.Now().Add(8*time.Second)
		}
		m.opts.keep(func(k *Keeping) { k.viewed = f })
	}
	if msg.mode == "" || msg.sessionID != m.permissionSession() || msg.gen != m.permGen || len(m.permOut) > 0 {
		return
	}
	if msg.mode == core.PermBypass && !m.opts.AllowBypass || msg.mode == core.PermAuto && m.opts.NoAuto {
		msg.mode = core.PermManual // what the settings make of it
	}
	m.opts.Permission = msg.mode
}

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

// restoreMainPermission puts back the main conversation's mode on leaving a
// viewed session.
func (m *model) restoreMainPermission() {
	if m.viewPermSaved != nil {
		m.opts.Permission, m.viewPermSaved = *m.viewPermSaved, nil
		m.permGen++
	}
}
