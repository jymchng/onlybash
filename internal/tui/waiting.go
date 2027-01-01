package tui

// Waiting for a slow answer, and asking again after a failed one
// (docs/tui.md, "Panels: empty, loading, failed").

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
)

// waitTexts are the commands whose answer comes later under the command, so
// nothing else on screen says that they work. fixed: it changes something, so
// leaving it would hide what it did.
var waitTexts = map[string]struct {
	text  string
	fixed bool
}{
	"/resume":         {i18n.Mark("Reading the conversations…"), false},
	"/rewind":         {"", false}, // its own notice, which names the step
	"/schedule":       {i18n.Mark("Asking the daemon…"), false},
	"/reload-skills":  {i18n.Mark("Reading the skills…"), false},
	"/restart-daemon": {i18n.Mark("Asking the daemon what it runs…"), false},
	"/goal-max":       {i18n.Mark("Asking the daemon…"), true},
	"/branch":         {i18n.Mark("Copying the conversation…"), true},
	"/fork":           {i18n.Mark("Copying the conversation…"), true},
	"/subtask":        {i18n.Mark("Starting the subagent…"), true},
	"/stop":           {i18n.Mark("Stopping the session…"), true},
	"/sandbox":        {i18n.Mark("Trying the sandbox…"), false},
	"/list-agents":    {i18n.Mark("Asking the daemon…"), false},
	"/background":     {i18n.Mark("Moving the session to the background…"), true},
}

// waitDelay is how long a command may take before it says that it waits.
const waitDelay = 400 * time.Millisecond

// waitState is one such command until its answer comes.
type waitState struct {
	command, text      string
	fixed, shown, left bool
}

// waitShowMsg is the end of waitDelay; waitedMsg is the answer.
type waitShowMsg struct{ w *waitState }
type waitedMsg struct {
	w   *waitState
	msg tea.Msg
}

// waitFor runs a command's cmd and shows what it waits for until the answer.
func (m *model) waitFor(name, args string, cmd tea.Cmd) tea.Cmd {
	t, ok := waitTexts[name]
	if !ok || cmd == nil {
		return cmd
	}
	fixed := t.fixed || name == "/rewind" && strings.TrimSpace(args) == "undo"
	w := &waitState{command: strings.TrimSpace(name + " " + args), text: i18n.Look(t.text), fixed: fixed}
	if w.text == "" {
		w.text = m.toast
	}
	m.waiting = w
	return tea.Batch(
		func() tea.Msg { return waitedMsg{w, cmd()} },
		tea.Tick(waitDelay, func(time.Time) tea.Msg { return waitShowMsg{w} }))
}

// leaveWait is esc: the answer is dropped when it comes.
func (m *model) leaveWait() bool {
	w := m.waiting
	if w == nil || w.fixed {
		return false
	}
	w.left, m.waiting, m.toast = true, nil, ""
	m.sessionReply(w.command, i18n.T("Cancelled."), false)
	return true
}

// notice is the passing line above the prompt, "" for none.
func (m *model) notice() string {
	if w := m.waiting; w != nil && w.shown {
		if w.fixed {
			return w.text
		}
		return w.text + i18n.T(" esc to cancel")
	}
	if time.Now().Before(m.toastUntil) {
		return m.toast
	}
	return ""
}

// noticeEnds draws the screen again when the time of the notice is over: with
// nobody typing nothing else would take it away.
func (m *model) noticeEnds() tea.Cmd {
	left := time.Until(m.toastUntil)
	if m.toast == "" || left <= 0 {
		return nil
	}
	return tea.Tick(left, func(time.Time) tea.Msg { return exitDisarmMsg{} })
}

// retryHint ends the hint line of a panel that could not be read.
var retryHint = i18n.Mark("ctrl+r to try again · esc to close")

// retryPanel is ctrl+r: the open panel is read again if it could not be.
func (m *model) retryPanel() (tea.Cmd, bool) {
	switch {
	case m.picker != nil && m.picker.err != nil:
		return m.openModelPicker(), true
	case m.memoryPanel != nil && m.memoryPanel.unread:
		m.openMemory()
	case m.skillsPanel != nil && m.skillsPanel.err != "":
		m.skillsPanel.err, m.skillsPanel.loading = "", true
		return m.loadSkills(true), true
	case m.mcpPanel != nil && m.mcpPanel.page == "" && m.mcpPanel.err != "":
		m.mcpPanel.err, m.mcpPanel.loading = "", true
		return m.loadMCP(true, false), true
	case m.hooksPanel != nil && m.hooksPanel.page == nil && m.hooksPanel.err != "":
		return m.openHooksSheet(), true
	case m.pluginPanel != nil && m.pluginPanel.busy == "" && m.pluginPanel.staged == nil && m.pluginPanel.partial:
		return m.pluginCommand(""), true
	case m.permPanel != nil && len(m.permPanel.unread) > 0:
		m.permPanel.unread = unreadSettings()
	default:
		return nil, false
	}
	return nil, true
}
