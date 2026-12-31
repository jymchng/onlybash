package tui

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// resumeRow is one conversation /resume can switch to.
type resumeRow struct {
	_         [0]func()
	id, title string
	prompt    string // the newest one
	auto      bool   // title is the first prompt
	when      time.Time
	dir       string // where it was started
}

// resumeListMsg lists this project's conversations for the /resume picker.
type resumeListMsg struct {
	command string
	dir     string
	query   string
	rows    []resumeRow
	hidden  map[string]bool // the archived ones
	there   *resumeRow      // the one that was named: it opens in its worktree
	trees   bool            // list those of all worktrees
	err     error
}

// resumedMsg switches the terminal to another conversation.
type resumedMsg struct {
	command   string
	id, title string
	auto      bool // title is not a name the person gave
	entries   []map[string]any
	earlier   int                 // entries before these, loaded after (PRD-049)
	mode      core.PermissionMode // the one it was in
	tree      *core.SessionWorktree
	mainAgent string
	flags     map[string]string // that it keeps, nil for the terminal's
	err       error
}

// resumeCommand runs /resume [n|id|title|text]: a number (1 is the newest),
// an ID or an exact title switches to that conversation and shows its
// transcript, as `onlybash --resume` does at start. Without one, or with
// other text to search for, it opens the picker (PRD-077).
func (m *model) resumeCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/resume " + args)
	c := m.opts.Client
	if c == nil {
		m.sessionReply(command, i18n.T("No server to resume from."), true)
		return nil
	}
	if m.running {
		m.sessionReply(command, i18n.T("Wait for the turn to finish before switching conversations."), true)
		return nil
	}
	sel, current, remote := strings.TrimSpace(args), m.sessionID, m.opts.RemoteServer
	ws, _ := os.Getwd()
	ws, _ = filepath.Abs(ws)
	kept, own := m.opts.kept().Read, m.ownFlags()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		rows, err := projectConversations(ctx, c, ws, current)
		var hidden map[string]bool
		if err == nil {
			hidden, err = c.Archived(ctx)
		}
		if err != nil || sel == "" {
			return resumeListMsg{command: command, dir: ws, rows: rows, hidden: hidden, err: err}
		}
		var pick *resumeRow
		if n, err := strconv.Atoi(sel); err == nil { // counted as the picker lists them
			for i := range rows {
				if hidden[rows[i].id] {
					continue
				}
				if n--; n == 0 {
					pick = &rows[i]
				}
			}
		}
		for i := range rows {
			if pick == nil && rows[i].id == sel {
				pick = &rows[i]
			}
		}
		if pick == nil && strings.HasPrefix(sel, "ses_") {
			pick = &resumeRow{id: sel}
		}
		if pick == nil {
			var several, trees bool
			pick, several, trees, err = named(ctx, c, ws, sel, current, rows, hidden, remote)
			switch {
			case err != nil:
				return resumeListMsg{command: command, err: err}
			case pick != nil && trees && OpensThere(pick.dir):
				return resumeListMsg{command: command, there: pick}
			case pick == nil:
				return resumeListMsg{command: command, dir: ws, query: sel, rows: rows, hidden: hidden, trees: several && trees}
			}
		}
		entries, earlier, err := ResumeEntries(ctx, c, pick.id)
		if err != nil && !client.IsNotFound(err) {
			return resumedMsg{command: command, err: err}
		}
		s, err := c.GetSession(ctx, pick.id)
		if err != nil {
			return resumedMsg{command: command, err: err}
		}
		var flags map[string]string
		if s.HasFlags() && kept != nil {
			if flags, err = kept(ctx, c, s.ID, own); err != nil {
				return resumedMsg{command: command, err: err}
			}
		}
		title, auto := pick.title, pick.auto
		if title == "" || s.TitleAuto {
			title, auto = s.Title, s.Title == "" || s.TitleAuto
		}
		return resumedMsg{command: command, id: pick.id, title: title, auto: auto, entries: entries, earlier: earlier, mode: s.PermissionMode, tree: s.Worktree, mainAgent: s.MainAgent, flags: flags}
	}
}

// projectConversations lists the conversations started in ws, newest first,
// leaving out the current one.
func projectConversations(ctx context.Context, c *client.Client, ws, current string) ([]resumeRow, error) {
	tasks, titles, err := c.Conversations(ctx, ws)
	if err != nil {
		return nil, err
	}
	return conversationRows(tasks, titles, current, func(dir string) bool { return dir == ws }), nil
}

// conversationRows are the conversations of tasks, newest first, without the current
// one and those of folders that are not in.
func conversationRows(tasks []*core.Task, titles map[string]string, current string, in func(dir string) bool) []resumeRow {
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].CreatedAt.After(tasks[j].CreatedAt) })
	var rows []resumeRow
	seen := map[string]bool{current: true}
	for _, t := range tasks {
		dir := t.Metadata["project_dir"]
		if t.ParentTaskID != "" || t.SessionID == "" || seen[t.SessionID] || t.Metadata["no_session_persistence"] == "true" || !in(dir) {
			continue
		}
		seen[t.SessionID] = true
		title := titles[t.SessionID]
		if title == "" {
			title = firstLine(typedPrompt(t.Input))
		}
		rows = append(rows, resumeRow{id: t.SessionID, title: title, auto: titles[t.SessionID] == "", prompt: typedPrompt(t.Input), when: t.CreatedAt, dir: dir})
	}
	return rows
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:59]) + "…"
	}
	return s
}

// agoLabel writes how long ago t was: "just now", "5 minutes ago".
func agoLabel(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return i18n.T("just now")
	case d < time.Hour:
		return i18n.N(int(d.Minutes()), "%d minute ago", "%d minutes ago")
	case d < 24*time.Hour:
		return i18n.N(int(d.Hours()), "%d hour ago", "%d hours ago")
	}
	return i18n.N(int(d.Hours()/24), "%d day ago", "%d days ago")
}

// openResumePicker shows the conversations; also when this folder has none,
// for those of the other folders.
func (m *model) openResumePicker(msg resumeListMsg) tea.Cmd {
	switch {
	case msg.err != nil:
		m.sessionReply(msg.command, m.errText(msg.err, msg.command), true)
	case m.running:
		m.sessionReply(msg.command, i18n.T("Wait for the turn to finish before switching conversations."), true)
	case msg.there != nil:
		return m.moveTo(msg.command, msg.there.dir, msg.there.id)
	default:
		m.resumePanel, m.panelFocus = newResumePicker(m.opts.Client, msg.dir, msg.rows, m.styles, m.errTextLater()), false
		p := m.resumePanel
		p.look.remote, p.look.current, p.look.typing = m.opts.RemoteServer, m.sessionID, msg.query != ""
		p.look.trees = msg.trees
		p.Hide(msg.hidden)
		return tea.Batch(p.SetQuery(safeLine(msg.query)), p.Start())
	}
	return nil
}

// updateResumePicker hands the picker a key or a search result.
func (m *model) updateResumePicker(msg tea.Msg) tea.Cmd {
	p := m.resumePanel
	if p == nil {
		return nil
	}
	cmd, action := p.Update(msg)
	switch action {
	case ResumeChosen:
		m.resumePanel = nil
		switch dir, place := p.Place(); place {
		case PlaceTree:
			return m.moveTo("/resume "+p.Selected(), dir, p.Selected())
		case PlaceElsewhere:
			m.sessionReply("/resume", CopyResume(dir, p.Selected()), false)
			return nil
		}
		return m.execCommandArgs("/resume", p.Selected()) // esc leaves it while it loads
	case ResumeClosed:
		m.resumePanel = nil
	}
	return cmd
}
