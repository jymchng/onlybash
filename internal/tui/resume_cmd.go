package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
)

// resumeRow is one conversation /resume can switch to.
type resumeRow struct {
	id, title string
	auto      bool // title is the first prompt
	when      time.Time
}

// resumeListMsg lists this project's conversations for /resume.
type resumeListMsg struct {
	command string
	rows    []resumeRow
	err     error
}

// resumedMsg switches the terminal to another conversation.
type resumedMsg struct {
	command   string
	id, title string
	auto      bool // title is not a name the person gave
	entries   []map[string]any
	earlier   int // entries before these, loaded after (PRD-049)
	err       error
}

// resumeCommand runs /resume [n|id|title]: with no argument it lists this
// project's conversations, newest first; with one it switches to it and
// shows its transcript, as `onlybash --resume` does at start.
func (m *model) resumeCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/resume " + args)
	c := m.opts.Client
	if c == nil {
		m.sessionReply(command, "No server to resume from.", true)
		return nil
	}
	if m.running {
		m.sessionReply(command, "Wait for the turn to finish before switching conversations.", true)
		return nil
	}
	sel, current := strings.TrimSpace(args), m.sessionID
	ws, _ := os.Getwd()
	ws, _ = filepath.Abs(ws)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		rows, err := projectConversations(ctx, c, ws, current)
		if err != nil || sel == "" {
			return resumeListMsg{command: command, rows: rows, err: err}
		}
		var pick *resumeRow
		if n, err := strconv.Atoi(sel); err == nil && n >= 1 && n <= len(rows) {
			pick = &rows[n-1]
		}
		for i := range rows {
			if pick == nil && (rows[i].id == sel || strings.EqualFold(rows[i].title, sel)) {
				pick = &rows[i]
			}
		}
		if pick == nil && strings.HasPrefix(sel, "ses_") {
			pick = &resumeRow{id: sel}
		}
		if pick == nil {
			return resumedMsg{command: command, err: fmt.Errorf("no conversation %q here; /resume lists them", sel)}
		}
		entries, earlier, err := ResumeEntries(ctx, c, pick.id)
		if err != nil && !client.IsNotFound(err) {
			return resumedMsg{command: command, err: err}
		}
		title, auto := pick.title, pick.auto
		if title == "" {
			if s, err := c.GetSession(ctx, pick.id); err == nil {
				title, auto = s.Title, s.Title == ""
			} else {
				return resumedMsg{command: command, err: err}
			}
		}
		return resumedMsg{command: command, id: pick.id, title: title, auto: auto, entries: entries, earlier: earlier}
	}
}

// projectConversations lists the conversations started in ws, newest first,
// leaving out the current one.
func projectConversations(ctx context.Context, c *client.Client, ws, current string) ([]resumeRow, error) {
	tasks, err := c.ListTasks(ctx, nil)
	if err != nil {
		return nil, err
	}
	sessions, err := c.ListSessions(ctx, nil)
	if err != nil {
		return nil, err
	}
	titles := map[string]string{}
	for _, s := range sessions {
		titles[s.ID] = s.Title
	}
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].CreatedAt.After(tasks[j].CreatedAt) })
	var rows []resumeRow
	seen := map[string]bool{current: true}
	for _, t := range tasks {
		if t.ParentTaskID != "" || t.SessionID == "" || seen[t.SessionID] || t.Metadata["project_dir"] != ws {
			continue
		}
		seen[t.SessionID] = true
		title := titles[t.SessionID]
		if title == "" {
			title = firstLine(t.Input)
		}
		rows = append(rows, resumeRow{id: t.SessionID, title: title, auto: titles[t.SessionID] == "", when: t.CreatedAt})
	}
	return rows, nil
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
	unit := func(n int, word string) string {
		if n == 1 {
			return "1 " + word + " ago"
		}
		return fmt.Sprintf("%d %ss ago", n, word)
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return unit(int(d.Minutes()), "minute")
	case d < 24*time.Hour:
		return unit(int(d.Hours()), "hour")
	}
	return unit(int(d.Hours()/24), "day")
}

// resumeListText numbers the conversations for /resume.
func resumeListText(rows []resumeRow) string {
	if len(rows) == 0 {
		return "No other conversations in this project."
	}
	var b strings.Builder
	b.WriteString("Conversations in this project (resume one with /resume <n>):")
	for i, r := range rows {
		if i == 15 {
			fmt.Fprintf(&b, "\n… and %d more", len(rows)-15)
			break
		}
		fmt.Fprintf(&b, "\n%2d. %s · %s · %s", i+1, firstNonEmptyStr(r.title, "(untitled)"), agoLabel(r.when), r.id)
	}
	return b.String()
}
