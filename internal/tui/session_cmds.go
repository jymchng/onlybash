package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/termtext"
)

// BackgroundedError is what Run returns when /background sent the session
// to the background: the TUI quit, the session keeps running in the daemon.
type BackgroundedError struct {
	SessionID string
	Title     string
}

func (e *BackgroundedError) Error() string {
	return "session " + e.SessionID + " sent to the background"
}

// sessionReply appends a "⎿" result line under the typed command, as the
// reference prints command results.
func (m *model) sessionReply(command, text string, failed bool) {
	// The result sits directly under the command, as /goal's does.
	m.history = append(m.history, strings.TrimSuffix(RenderUserTurn(m.opts, wrapPrompt(command, m.contentWidth())), "\n"))
	style := m.styles.dim
	if failed {
		style = m.styles.red
	}
	const indent = "     "
	wrapped := ansi.Wrap(text, max(1, m.contentWidth()-len(indent)), "/")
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
	if name == "" {
		name = titleFromPrompt(m.firstPrompt())
	}
	if name == "" {
		m.sessionReply(command, "Couldn't generate a name: no conversation yet. Usage: /rename <name>", true)
		return nil
	}
	m.opts.SessionTitle = name
	m.sessionReply(command, "Session renamed to: "+name, false)
	setTitle := tea.SetWindowTitle(termtext.Printable(name))
	if m.sessionID == "" || m.opts.Client == nil {
		m.pendingTitle = name // applied once the session exists
		return setTitle
	}
	return tea.Batch(setTitle, m.saveTitle(m.sessionID, name))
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

// exportCommand runs /export [file]: the conversation as plain text, saved
// in the current folder (conversation-<date>-<time>.txt by default).
func (m *model) exportCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/export " + args)
	name := strings.TrimSpace(args)
	if name == "" {
		name = "conversation-" + time.Now().Format("2006-01-02-150405") + ".txt"
	} else if filepath.Ext(name) == "" {
		name += ".txt"
	}
	path := name
	if !filepath.IsAbs(path) {
		if dir, err := os.Getwd(); err == nil {
			path = filepath.Join(dir, name)
		}
	}
	text := m.exportText()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		m.sessionReply(command, "Failed to export the conversation. "+m.errText(err, "/export <file>"), true)
		return nil
	}
	m.sessionReply(command, "Conversation exported to "+path, false)
	return nil
}

// exportText is the main conversation as shown, without colour codes or
// trailing spaces.
func (m *model) exportText() string {
	body := strings.Replace(strings.Join(m.history, ""), headerMarker, RenderHeader(m.opts, m.contentWidth()), 1)
	body, _ = m.expandErrors(body)
	lines := strings.Split(stripANSI(body), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRightFunc(l, unicode.IsSpace)
	}
	return strings.TrimSpace(strings.Join(lines, "\n")) + "\n"
}

// backgroundCommand runs /background: the session is kept in the agents
// hub and the terminal is freed; its work goes on in the daemon.
func (m *model) backgroundCommand() tea.Cmd {
	if m.sessionID == "" || m.opts.Client == nil {
		m.sessionReply("/background", "Nothing to background yet. Send a message first.", true)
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
func cleanTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, stripANSI(s))
	return strings.Join(strings.Fields(s), " ")
}

// titleFromPrompt makes a short name from the conversation's first prompt.
func titleFromPrompt(prompt string) string {
	words := strings.Fields(cleanTitle(prompt))
	if len(words) > 6 {
		words = words[:6]
	}
	title := strings.Join(words, " ")
	if r := []rune(title); len(r) > 48 {
		title = string(r[:48]) + "…"
	}
	return title
}

// Notice is printed after the TUI exits for /background.
func (e *BackgroundedError) Notice() string {
	label := e.SessionID
	if e.Title != "" {
		label += " · " + e.Title
	}
	return fmt.Sprintf("Session %s is in the background. Reopen it with: onlybash attach %s", label, e.SessionID)
}
