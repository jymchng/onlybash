package tui

// A session opened from the agents hub or /tasks is shown over the
// conversation this terminal was started with (card #544). What a person does
// there is meant for the session on the screen: a command acts on it, or says
// that it does not. It never changes the other conversation unseen.

import (
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
)

// openedSession is the session opened from the hub or /tasks that is on the
// screen, nil for the terminal's own conversation and for its subagents.
func (m *model) openedSession() *subagentEntry {
	if m.viewKey == "" || m.viewEntry == nil || !m.viewEntry.HubSession {
		return nil
	}
	return m.viewEntry
}

// notHere are the commands that act on, or tell about, the terminal's own
// conversation only. false: with something typed behind them.
var notHere = map[string]bool{
	"/compact": true, "/rewind": true, "/background": true, "/branch": true, "/fork": true, "/subtask": true, "/init": true,
	"/add-dir": true, "/btw": true, "/recap": true, "/export": true, "/copy": true, "/context": true, "/diff": true, "/goal-max": true,
	"/resume": true, "/cd": true, "/restart": true, "/debug": true, "/statusline": true,
	"/plan": false, "/doctor": false, // the words are a prompt
	"/permissions": false, // the words are a rule, saved for this terminal's folder
}

// refusedHere says so when a command would act on a conversation that is not
// on the screen, and reports that it did.
func (m *model) refusedHere(name, args string) bool {
	e := m.openedSession()
	if e == nil {
		return false
	}
	if !hasCommand(m.skillCmds, name) {
		command := fullCommandName(name)
		always, listed := notHere[command]
		if command == "/permissions" {
			dir, err := os.Getwd()
			always = err != nil || e.Directory != dir // the panel has the rules of this folder
		}
		if !listed || !always && strings.TrimSpace(args) == "" {
			return false
		}
	}
	m.viewReply(strings.TrimSpace(name+" "+args), notHereText(name, e.SessionID), true)
	return true
}

func notHereText(what, session string) string {
	return i18n.F("%s did not run: it would act on another conversation, not on this session. To use it here, open the session by itself: onlybash attach %s", what, session)
}

// viewReply is sessionReply on the screen of an agent or an opened session.
func (m *model) viewReply(command, text string, failed bool) {
	at := len(m.history)
	m.sessionReply(command, text, failed)
	said := strings.Join(m.history[at:], "")
	m.history = m.history[:at]
	m.goalViewNote(said)
}

// renameOpened is /rename in an opened session.
func (m *model) renameOpened(e *subagentEntry, command, name string) tea.Cmd {
	if name == "" && m.view != nil && m.view.replay != nil {
		name = titleFromPrompt(m.view.replay.view(m).firstPrompt())
	}
	if name == "" {
		m.viewReply(command, i18n.T("Couldn't generate a name: no conversation yet. Usage: /rename <name>"), true)
		return nil
	}
	e.Title, e.Name = name, name
	m.syncPlaceholder()
	m.permGen++ // what was read of the session before has the old name
	m.viewReply(command, i18n.T("Session renamed to: ")+name, false)
	if m.opts.Client == nil {
		return nil
	}
	save, key := m.saveTitle(e.SessionID, name), m.viewKey
	return func() tea.Msg {
		if failed, ok := save().(commandResultMsg); ok {
			return agentActionMsg{key: key, what: "rename", err: failed.err}
		}
		return nil
	}
}

// inMain runs f for the terminal's own conversation while another is on the
// screen: what waited in its queue was typed there.
func (m *model) inMain(f func() tea.Cmd) tea.Cmd {
	key, entry := m.viewKey, m.viewEntry
	m.viewKey, m.viewEntry = "", nil
	cmd := f()
	if m.viewKey == "" {
		m.viewKey, m.viewEntry = key, entry
	}
	return cmd
}
