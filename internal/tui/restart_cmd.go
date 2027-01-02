package tui

// /restart starts this terminal's program again on the same conversation, with
// an update that was installed meanwhile, and /notifications lists what the
// window said in passing or still waits for the person.

import (
	"os"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/mcp"
)

var updatedNote = i18n.Mark("OnlyBash's program file has changed · /restart goes on with the new one")

func (m *model) restartCommand() tea.Cmd {
	say := func(text string) tea.Cmd {
		m.sessionReply("/restart", text, true)
		return nil
	}
	cwd, err := os.Getwd()
	switch {
	case err != nil:
		return say(m.errText(err, "/restart"))
	case m.opts.RemoteServer:
		return say(i18n.T("This session runs on another server. Leave with /exit and open it again."))
	case m.viewedEntry() != nil:
		return say(i18n.T("/restart is for the conversation this terminal was started with; esc returns to it."))
	case m.opts.NewProgram == nil:
		return say(i18n.T("/restart needs OnlyBash's own terminal client."))
	case m.flow.active():
		return say(i18n.T("goal-max is at work. Let it finish, or cancel it first."))
	}
	if elsewhere := len(m.waitsElsewhere()) > 0; m.opts.NewProgram() && (len(m.queued) > 0 || elsewhere || m.stashedDraft != nil) {
		// The new version is another process: what is only here would be lost.
		if len(m.queued) > 0 || elsewhere {
			return say(i18n.T("Not restarted: messages wait to be sent, and the new version would not have them."))
		}
		return say(i18n.T("Not restarted: a text is stashed (ctrl+s), and the new version would not have it."))
	}
	m.leaveFor(&MovedError{Dir: cwd, Restart: true})
	return tea.Quit
}

// leaveFor ends this client for the one that e describes, on this conversation.
func (m *model) leaveFor(e *MovedError) {
	m.closeStream()
	o := &m.opts
	e.SessionID, e.Attached, e.NewSession = m.sessionID, o.Attached, o.NewSession && !m.used
	e.Title, e.TitleAuto = firstNonEmptyStr(o.SessionTitle, m.pendingTitle), m.titleAuto
	e.Permission, e.Effort, e.AddDirs = o.Permission, o.Effort, o.AddDirs
	e.Visits = m.visits()
	e.AllowedTools, e.Denied, e.DebugLog = o.AllowedTools, o.DisallowedTools, o.DebugLog
	if own := o.kept().Own; own != nil {
		e.Kept, e.Own = o.Flags(), own
	}
	m.moved = e
}

// noticeLog is what the window said in passing.
type noticeLog struct {
	rows    []passed
	updated bool // it was said that there is a new version
}

type passed struct {
	at   time.Time
	text string
}

const passedRows = 50

// keepNotice remembers the line above the prompt when it is a new one, and
// says after a turn that a new version is there.
func (m *model) keepNotice(was *model) {
	if m.provenance == nil || m.noted == nil {
		return
	}
	if m.opts.NewProgram != nil && was.running && !m.running && !m.noted.updated && m.opts.NewProgram() {
		m.noted.updated = true
		m.toast, m.toastUntil = i18n.Look(updatedNote), time.Now().Add(8*time.Second)
	}
	if m.toast == "" || m.toast == was.toast && m.toastUntil.Equal(was.toastUntil) {
		return
	}
	rows := m.noted.rows
	if n := len(rows); n > 0 && rows[n-1].text == m.toast {
		rows = rows[:n-1]
	}
	rows = append(rows, passed{time.Now(), m.toast})
	m.noted.rows = rows[max(0, len(rows)-passedRows):]
}

// notificationsCommand is /notifications.
func (m *model) notificationsCommand() {
	var now []string
	if m.opts.NewProgram != nil && m.opts.NewProgram() {
		now = append(now, i18n.Look(updatedNote))
	}
	if m.opts.Warning != "" {
		now = append(now, strings.Split(m.opts.Warning, "\n\n")...)
	}
	for _, s := range m.mcpStatus {
		switch {
		case s.State == mcp.StateNeedsApproval:
			now = append(now, i18n.F("MCP server %s waits for your approval · /mcp", shownText(s.Name)))
		case s.State == mcp.StateFailed && s.OAuth && !s.SignedIn:
			now = append(now, i18n.F("MCP server %s needs you to sign in · /mcp", shownText(s.Name)))
		case s.State == mcp.StateFailed:
			now = append(now, i18n.F("MCP server %s failed: %s · /mcp", shownText(s.Name), previewOneLine(s.Error)))
		}
	}
	var out []string
	for _, n := range now {
		out = append(out, "⚠ "+n)
	}
	if m.noted != nil {
		for _, p := range slices.Backward(m.noted.rows) {
			out = append(out, m.opts.clock(p.at)+"  "+p.text)
		}
	}
	if len(out) == 0 {
		out = []string{i18n.T("No notifications in this session.")}
	}
	m.sessionReply("/notifications", strings.Join(out, "\n"), false)
}
