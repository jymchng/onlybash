package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// BackgroundedError is what Run returns when /background sent the session
// to the background: the TUI quit, the session keeps running in the daemon.
// With Stopped, /stop ended its work instead.
type BackgroundedError struct {
	SessionID string
	Title     string
	Stopped   bool
	notes     string // what the SessionEnd hooks said
}

func (e *BackgroundedError) Error() string {
	return "session " + e.SessionID + " sent to the background"
}

// sessionReply appends a "⎿" result line under the typed command, as the
// reference prints command results.
func (m *model) sessionReply(command, text string, failed bool) {
	// The result sits directly under the command, as /goal's does.
	m.history = append(m.history, strings.TrimSuffix(RenderUserTurn(&m.opts, wrapPrompt(command, flowWidth)), "\n"))
	style := m.styles.dim
	if failed {
		style = m.styles.red
	}
	const indent = "     "
	wrapped := ansi.Wrap(text, flowWidth, "/")
	lines := strings.Split(wrapped, "\n")
	for i, l := range lines {
		lines[i] = style.Render(l)
	}
	m.history = append(m.history, m.styles.dim.Render("  ⎿  ")+strings.Join(lines, "\n"+indent)+"\n\n")
}

// renameCommand runs /rename [name]. Without a name one is made from the
// conversation's first prompt; with no conversation it says how to name it,
// as Claude Code does.
func (m *model) renameCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/rename " + args)
	name := cleanTitle(args)
	if e := m.openedSession(); e != nil {
		return m.renameOpened(e, command, name)
	}
	if name == "" {
		name = titleFromPrompt(m.firstPrompt())
	}
	if name == "" {
		m.sessionReply(command, i18n.T("Couldn't generate a name: no conversation yet. Usage: /rename <name>"), true)
		return nil
	}
	m.opts.SessionTitle, m.titleAuto = name, false
	m.sessionReply(command, i18n.T("Session renamed to: ")+name, false)
	if m.viewKey != "" { // a subagent is on the screen: as in Claude Code, main is meant
		m.viewReply(command, i18n.T("Session renamed to: ")+name, false)
	}
	if m.sessionID == "" || m.opts.Client == nil {
		m.pendingTitle = name // applied once the session exists
		return nil
	}
	return m.saveTitle(m.sessionID, name)
}

// firstPrompt is the conversation's first prompt that is not a command,
// read from the transcript as shown (resumed turns included).
func (m *model) firstPrompt() string {
	for _, chunk := range m.history {
		if chunk == headerMarker {
			continue
		}
		for _, line := range strings.Split(stripANSI(chunk), "\n") {
			text, ok := strings.CutPrefix(strings.TrimSpace(line), "❯ ")
			if ok && text != "" && !strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "!") {
				return text
			}
		}
	}
	return ""
}

// saveTitle stores a session's title on the server.
func (m *model) saveTitle(sessionID, title string) tea.Cmd {
	c := m.opts.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if err := c.RenameSession(ctx, sessionID, title); err != nil {
			return commandResultMsg{label: "rename", err: err}
		}
		return nil
	}
}

// backgroundCommand runs /background: the session is kept in the agents
// hub and the terminal is freed; its work goes on in the daemon.
func (m *model) backgroundCommand(args string) tea.Cmd {
	if prompt := strings.TrimSpace(args); prompt != "" {
		return m.backgroundPrompt(prompt)
	}
	if m.sessionID == "" || m.opts.Client == nil {
		m.sessionReply("/background", i18n.T("Nothing to background yet. Send a message first."), true)
		return nil
	}
	c, id, title := m.opts.Client, m.sessionID, m.opts.SessionTitle
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if err := c.SetSessionBackground(ctx, id, true, ""); err != nil {
			return commandResultMsg{label: "background", err: err}
		}
		return backgroundedMsg{sessionID: id, title: title}
	}
}

// backgroundedMsg reports that the session is now a background session.
type backgroundedMsg struct{ sessionID, title string }

// cleanTitle keeps a title to one printable line.
func cleanTitle(s string) string { return termtext.OneLine(s) }

// titleFromPrompt makes a short name from the conversation's first prompt.
func titleFromPrompt(prompt string) string { return termtext.FirstWords(prompt) }

// Notice is printed after the TUI exits for /background.
func (e *BackgroundedError) Notice() string {
	label := e.SessionID
	if e.Title != "" {
		label += " · " + e.Title
	}
	if e.Stopped {
		return e.notes + i18n.F("Session %s is stopped. Its conversation is kept: onlybash --resume %s", label, e.SessionID)
	}
	return i18n.F("Session %s is in the background. Reopen it with: onlybash attach %s", label, e.SessionID)
}

// takenForProgram shows client.TaskRef.TakenForProgram at the first prompt.
func (m *model) takenForProgram(text string) {
	if text != "" && !m.used {
		m.history = append(m.history, m.styles.red.Render(ansi.Wrap("⚠ "+text, flowWidth, "/"))+"\n\n")
	}
}
