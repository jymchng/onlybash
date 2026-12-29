package tui

// Daemon switching from the TUI (PRD-052): /restart-daemon restarts the
// per-user daemon now, after a confirmation naming what it stops, and a
// daemon.handover notice rebinds the client to the next daemon once the
// old one exits. The client pointer is shared, so every stream and poll
// follows the rebind.

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
)

// restartInfoMsg is what the daemon runs, read before asking to confirm.
type restartInfoMsg struct {
	tasks, shells int
	err           error
}

// daemonReboundMsg reports a restart or handover's end.
type daemonReboundMsg struct {
	restarted bool
	kept      bool // it was not restarted: the same one goes on
	url       string
	err       error
}

// restartDaemonCommand is /restart-daemon.
func (m *model) restartDaemonCommand() tea.Cmd {
	c := m.opts.Client
	if m.opts.RestartDaemon == nil || c == nil {
		m.sessionReply("/restart-daemon", i18n.T("This session does not use the per-user daemon (--server); restart that server yourself"), true)
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		info, err := c.RuntimeInfo(ctx)
		if err != nil {
			return restartInfoMsg{err: err}
		}
		if info.Unsaved != nil {
			info.RunningTasks-- // counted as one, so that no update comes in between
		}
		return restartInfoMsg{tasks: info.RunningTasks, shells: info.BackgroundShells}
	}
}

// applyRestartInfo asks to confirm when work would stop, else restarts.
func (m *model) applyRestartInfo(msg restartInfoMsg) tea.Cmd {
	if msg.err == nil && msg.tasks+msg.shells > 0 {
		m.confirmRestart = true
		m.sessionReply("/restart-daemon", i18n.F("Restarting stops %s and %s. Restart the daemon? (y/n)",
			i18n.N(msg.tasks, "%d running task", "%d running tasks"), i18n.N(msg.shells, "%d background shell", "%d background shells")), false)
		return nil
	}
	m.sessionReply("/restart-daemon", i18n.T("Restarting the daemon…"), false)
	return m.restartDaemon()
}

// answerRestart answers "Restart the daemon? (y/n)".
func (m *model) answerRestart(text string) tea.Cmd {
	m.confirmRestart = false
	m.addPrompt(text)
	if saidYes(text) {
		m.history = append(m.history, m.styles.dim.Render("  "+i18n.T("Restarting the daemon…"))+"\n\n")
		return m.restartDaemon()
	}
	m.history = append(m.history, m.styles.dim.Render("  "+i18n.T("Kept the daemon running"))+"\n\n")
	return nil
}

func (m *model) restartDaemon() tea.Cmd {
	c, restart := m.opts.Client, m.opts.RestartDaemon
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := restart(ctx); err != nil {
			_, gone := c.RuntimeInfo(ctx)
			return daemonReboundMsg{restarted: true, kept: gone == nil, err: err}
		}
		err := c.Reconnect(ctx)
		return daemonReboundMsg{restarted: true, url: c.BaseURL(), err: err}
	}
}

// rebindAfterHandover waits for the old daemon to exit and connects to the
// next one (Reconnect starts it).
func rebindAfterHandover(c *client.Client) tea.Cmd {
	if c == nil {
		return nil
	}
	if c.RemoteHost() != "" {
		return awaitHost(c)
	}
	old := c.BaseURL()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var err error
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
			case <-time.After(500 * time.Millisecond):
			}
			if err = c.Reconnect(ctx); err == nil && c.BaseURL() != old {
				return daemonReboundMsg{url: c.BaseURL()}
			}
		}
		if err == nil {
			err = errs.Errorf("the daemon at %s did not hand over", old)
		}
		return daemonReboundMsg{err: err}
	}
}

// awaitHost waits until the next daemon of another computer answers. The daemon
// here finds it, so the address stays the same (card #501).
func awaitHost(c *client.Client) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		was, err := c.RuntimeInfo(ctx)
		for same := 0; ctx.Err() == nil; {
			select {
			case <-ctx.Done():
			case <-time.After(500 * time.Millisecond):
			}
			info, now := c.RuntimeInfo(ctx)
			switch {
			case now != nil:
				err = now
			case err != nil || info.Version != was.Version || same == 6: // or it was the next one from the start
				return daemonReboundMsg{url: c.RemoteHost()}
			default:
				same++
			}
		}
		return daemonReboundMsg{err: err}
	}
}

// handleHandoverNote reacts to a daemon.handover notice.
func (m *model) handleHandoverNote(n client.Notification) tea.Cmd {
	switch n.State {
	case "abandoned": // up to v0.8.207
		m.history = append(m.history, m.styles.yellow.Render("⚠ "+i18n.T("the daemon kept running: tasks were still busy when the handover limit passed · /restart-daemon switches now"))+"\n\n")
		return nil
	default:
		m.history = append(m.history, m.styles.dim.Render("  ↻ "+i18n.T("the daemon is switching to the installed version…"))+"\n\n")
		return rebindAfterHandover(m.opts.Client)
	}
}

// applyRebound reports the switch and re-opens the notification stream on
// the next daemon.
func (m *model) applyRebound(msg daemonReboundMsg) tea.Cmd {
	if msg.kept {
		m.history = append(m.history, m.errorLine(i18n.T("Not restarted: ")+msg.err.Error()))
		return nil
	}
	if msg.err != nil {
		text := m.errText(msg.err, "/restart-daemon")
		if text == msg.err.Error() { // only the reason, not yet what to do
			text += i18n.T(". onlybash logs says more; /restart-daemon tries again.")
		}
		m.history = append(m.history, m.errorLine(i18n.T("The daemon is not back. ")+text))
		return nil
	}
	verb := i18n.T("switched to the installed version")
	if msg.restarted {
		verb = i18n.T("restarted")
	}
	m.history = append(m.history, m.styles.dim.Render("  ↻ daemon "+verb+" · "+msg.url)+"\n\n")
	if m.notes != nil {
		if m.notes.Cancel != nil {
			m.notes.Cancel()
		}
		m.notes = nil
	}
	return tea.Batch(m.openNotes(), m.checkServerWakes())
}
