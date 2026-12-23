package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/tui"
)

func conversationTasks(tasks []*core.Task, inScope func(string) bool) []*core.Task {
	var rows []*core.Task
	seen := map[string]bool{}
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].CreatedAt.After(tasks[j].CreatedAt) })
	for _, t := range tasks {
		if t.Metadata["no_session_persistence"] == "true" {
			continue // its session is gone, or was there before this task
		}
		if t.ParentTaskID != "" || t.SessionID == "" || seen[t.SessionID] || !inScope(t.Metadata["project_dir"]) {
			continue
		}
		rows = append(rows, t)
		seen[t.SessionID] = true
	}
	return rows
}

// The entries are the newest tui.ResumeTail; earlier is how many came
// before them (PRD-049), and fullTranscript fetches them all.
func selectConversation(ctx context.Context, c *client.Client, ws string, latest bool, args []string, out io.Writer) (_ *core.Session, _ []map[string]any, earlier int, _ error) {
	var id string
	if len(args) == 1 && strings.HasPrefix(args[0], "ses_") {
		id = args[0]
	} else {
		var err error
		if ws, err = filepath.Abs(ws); err != nil {
			return nil, nil, 0, err
		}
		here := func(dir string) bool { return dir == ws }
		var rows []*core.Task
		var titles map[string]string
		if latest {
			err = c.RecentConversationTasks(ctx, ws, func(tasks []*core.Task) bool {
				rows = conversationTasks(tasks, here)
				return len(rows) == 0
			})
		} else {
			var tasks []*core.Task
			tasks, titles, err = c.Conversations(ctx, ws)
			rows = conversationTasks(tasks, here)
		}
		if err != nil {
			return nil, nil, 0, err
		}
		if len(rows) == 0 {
			return nil, nil, 0, fmt.Errorf("no conversations in %s", ws)
		}
		id = rows[0].SessionID
		if !latest {
			picker := &conversationPicker{rows: rows, titles: titles}
			if len(args) == 1 {
				picker.query = args[0]
				for _, row := range rows {
					if strings.EqualFold(titles[row.SessionID], picker.query) {
						picker.chosen = row.SessionID
						break
					}
				}
			}
			if picker.chosen == "" {
				if f, ok := termtext.File(out); ok {
					out = f // the picker moves the cursor itself; its View is filtered
				}
				_, err := tea.NewProgram(picker, tea.WithContext(ctx), tea.WithOutput(out)).Run()
				if err != nil {
					return nil, nil, 0, err
				}
				if picker.chosen == "" {
					return nil, nil, 0, nil
				}
			}
			id = picker.chosen
		}
	}
	session, err := c.GetSession(ctx, id)
	if err != nil {
		return nil, nil, 0, err
	}
	entries, earlier, err := tui.ResumeEntries(ctx, c, id)
	if client.IsNotFound(err) {
		return session, nil, 0, nil
	} // An idle session has no transcript until its first turn.
	if err != nil {
		return nil, nil, 0, err
	}
	return session, entries, earlier, nil
}

// fullTranscript fetches every entry of a session's transcript.
func fullTranscript(ctx context.Context, c *client.Client, id string) ([]map[string]any, error) {
	tr, err := c.Transcript(ctx, id)
	if err != nil {
		return nil, err
	}
	raw, _ := tr["entries"].([]any)
	var entries []map[string]any
	for _, v := range raw {
		if entry, ok := v.(map[string]any); ok {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

type conversationPicker struct {
	rows     []*core.Task
	titles   map[string]string
	query    string
	selected int
	chosen   string
}

func (p *conversationPicker) filtered() []*core.Task {
	if p.query == "" {
		return p.rows
	}
	var rows []*core.Task
	for _, row := range p.rows {
		if strings.Contains(strings.ToLower(p.titles[row.SessionID]+" "+row.Input+" "+row.SessionID), strings.ToLower(p.query)) {
			rows = append(rows, row)
		}
	}
	return rows
}
func (p *conversationPicker) Init() tea.Cmd { return nil }
func (p *conversationPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "up":
			p.selected = max(0, p.selected-1)
		case "down":
			p.selected = max(0, min(len(p.filtered())-1, p.selected+1))
		case "enter":
			rows := p.filtered()
			if len(rows) == 0 {
				return p, nil
			}
			p.chosen = rows[p.selected].SessionID
			return p, tea.Quit
		case "esc", "ctrl+c":
			return p, tea.Quit
		case "backspace":
			r := []rune(p.query)
			if len(r) > 0 {
				p.query = string(r[:len(r)-1])
			}
			p.selected = 0
		default:
			if key.Type == tea.KeyRunes || key.Type == tea.KeySpace {
				p.query += key.String()
				p.selected = 0
			}
		}
	}
	return p, nil
}
func (p *conversationPicker) View() string {
	var b strings.Builder
	b.WriteString("Resume conversation\n\n")
	fmt.Fprintf(&b, "Search: %s\n\n", p.query)
	rows := p.filtered()
	if len(rows) == 0 {
		b.WriteString("No matching conversations\n")
	}
	start := max(0, p.selected-7)
	for i := start; i < min(start+8, len(rows)); i++ {
		prefix := "  "
		if i == p.selected {
			prefix = "❯ "
		}
		t := rows[i]
		label := p.titles[t.SessionID]
		if label == "" {
			label = t.Input
		}
		label = termtext.Printable(strings.Join(strings.Fields(label), " "))
		fmt.Fprintf(&b, "%s%.60s  %s\n", prefix, label, t.SessionID)
	}
	b.WriteString("\n↑/↓ select · enter resume · esc cancel\n")
	return termtext.Filter(b.String())
}

// resolveAttachment searches across projects, using the same display names as
// the hub. An exact ID wins even if other sessions have similar names.
func resolveAttachment(ctx context.Context, c *client.Client, query string) (*core.Session, error) {
	sessions, err := c.ListSessions(ctx, nil)
	if err != nil {
		return nil, err
	}
	for _, session := range sessions {
		if session.ID == query {
			return session, nil
		}
	}
	agents, err := c.ListAgents(ctx, client.AgentListFilter{})
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(agents))
	for _, a := range agents {
		names[a.ID] = a.Name
	}
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].CreatedAt.After(sessions[j].CreatedAt) })
	var matches []*core.Session
	var labels []string
	for _, s := range sessions {
		label := firstNonEmptyStr(s.Title, names[s.AgentID], s.AgentID)
		if strings.HasPrefix(s.ID, query) || strings.Contains(strings.ToLower(label), strings.ToLower(query)) {
			matches = append(matches, s)
			labels = append(labels, "  "+s.ID+"  "+label)
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no session matching %q. Run 'onlybash agents' to list sessions", query)
	case 1:
		return matches[0], nil
	default:
		return nil, fmt.Errorf("%d sessions match %q:\n%s\nUse more of the name, or the id.", len(matches), query, strings.Join(labels, "\n"))
	}
}

func attachmentLabel(id, name string) string {
	if name == "" {
		return "Session " + id
	}
	return "Session " + id + " · " + name
}

// resumedMode is the permission mode a stored conversation continues in when
// no flag names one; launch is the one a new conversation would start in.
// As in Claude Code, a conversation that is still open (live) keeps its own,
// bypassPermissions is not taken up again, and one picked from the list, or
// continued with -p, starts in launch. Where that would allow more than the
// conversation's own mode, OnlyBash keeps the conversation's.
func resumedMode(was, launch core.PermissionMode, live, fresh, noBypass bool) core.PermissionMode {
	switch {
	case was == "":
		return launch
	case live && was == core.PermBypass && noBypass:
		return core.PermManual // what the settings make of it
	case live:
		return was
	case was == core.PermBypass:
		return launch
	case fresh:
		return core.NarrowPermissionMode(launch, was)
	}
	return was
}
