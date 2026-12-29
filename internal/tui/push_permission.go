package tui

import (
	"context"
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// permissionPush is a mode chosen here for a session.
type permissionPush struct {
	sessionID string
	mode      core.PermissionMode
	again     bool // it did not arrive the first time, and the person knows
}

type permissionPushedMsg struct {
	unsaved string // what the server says when it could not store the mode
	err     error
}

// permissionAgainMsg sends a stricter mode that did not arrive once more.
type permissionAgainMsg struct {
	push permissionPush
	gen  int
}

// permissionAgainAfter is the wait before that.
const permissionAgainAfter = 3 * time.Second

func (m *model) sendPermission() tea.Cmd {
	c, p := m.opts.Client, m.permOut[0]
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		unsaved, err := c.ChangePermissionMode(ctx, p.sessionID, string(p.mode))
		return permissionPushedMsg{unsaved: unsaved, err: err}
	}
}

// permissionPushed sends the next change, or, when one failed, shows the mode
// that applies. A mode that allows less stays, whatever happened on the way: it
// is sent again, and with the next prompt.
func (m *model) permissionPushed(msg permissionPushedMsg) tea.Cmd {
	var sent permissionPush
	if len(m.permOut) > 0 {
		sent = m.permOut[0]
		m.permOut = append([]permissionPush(nil), m.permOut[1:]...)
	}
	stays := msg.err != nil && !refusedByServer(msg.err) && sent.mode != "" && sent.mode != m.permWas &&
		core.NarrowPermissionMode(m.permWas, sent.mode) == sent.mode
	switch {
	case stays && (sent.again || len(m.permOut) > 0): // said, or another is next
	case stays:
		m.history = append(m.history, m.errorLine(i18n.F("The mode %s has not reached the server. It stays here and is sent again until it has; a turn that runs now may still be allowed more. ", string(sent.mode))+m.errText(msg.err, "")))
	case msg.err != nil && !stays:
		m.history = append(m.history, m.errorLine(i18n.T("Could not change the permission mode. ")+m.errText(msg.err, "")))
	case msg.unsaved != "":
		m.history = append(m.history, m.noticeLine(stripANSI(msg.unsaved)))
	}
	if msg.err == nil {
		m.permWas = sent.mode
	}
	if len(m.permOut) > 0 {
		return m.sendPermission()
	}
	here := sent.sessionID == m.permissionSession()
	if stays {
		if !here {
			return nil
		}
		sent.again = true
		again := permissionAgainMsg{push: sent, gen: m.permGen}
		return tea.Tick(permissionAgainAfter, func(time.Time) tea.Msg { return again })
	}
	if msg.err != nil {
		if here && m.permWas != "" {
			m.opts.Permission = m.permWas // it still applies
		}
		return m.refreshPermission()
	}
	return nil
}

// pushPermissionAgain does so unless another mode was chosen since.
func (m *model) pushPermissionAgain(msg permissionAgainMsg) tea.Cmd {
	if msg.gen != m.permGen || msg.push.sessionID != m.permissionSession() || msg.push.mode != m.opts.Permission || len(m.permOut) > 0 {
		return nil
	}
	m.permOut = append(m.permOut, msg.push)
	return m.sendPermission()
}

// refusedByServer reports that the server read the request and said no.
func refusedByServer(err error) bool {
	var e *client.APIError
	return errors.As(err, &e) && e.Status < 500
}
