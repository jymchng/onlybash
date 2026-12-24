package tui

// The task list that a conversation shares with its agents (agent teams, card
// #416) takes the place of the checklist above the prompt. The daemon says when
// it changed; nothing polls. ctrl+t hides and shows it.

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/teamtask"
	"github.com/jymchng/onlybash/internal/termtext"
)

type teamTasksMsg struct {
	session string
	tasks   []*teamtask.Task
	err     error
}

func (m *model) loadTeamTasks() tea.Cmd {
	c, sid := m.opts.Client, m.sessionID
	if c == nil || sid == "" {
		return nil
	}
	return func() tea.Msg { return readTeamTasks(c, sid) }
}

func readTeamTasks(c *client.Client, session string) tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tasks, err := c.TeamTasks(ctx, session)
	return teamTasksMsg{session: session, tasks: tasks, err: err}
}

// applyTeamTasks shows a list that was read. One that cannot be read (an older
// daemon has none) leaves the screen as it is.
func (m *model) applyTeamTasks(msg teamTasksMsg) {
	if msg.err != nil || msg.session != m.sessionID || len(msg.tasks) == 0 && !m.teamList {
		return
	}
	m.teamList, m.todos = len(msg.tasks) > 0, nil
	for _, t := range msg.tasks {
		label := t.ID + ". " + t.Subject
		if t.Owner != "" {
			label += " (" + t.Owner + ")"
		}
		if len(t.BlockedBy) > 0 {
			label += " · waits for " + strings.Join(t.BlockedBy, ", ")
		}
		m.todos = append(m.todos, todoItem{Content: termtext.Printable(label), Status: t.Status})
	}
}

// todoBlock is the list above the prompt, "" when it is hidden or, between
// turns, when there is nothing left to do.
func (m *model) todoBlock() string {
	if m.hideTasks {
		return ""
	}
	if done, total := m.todoCounts(); !m.animationVisible() && (!m.teamList || done == total) {
		return ""
	}
	return RenderTodoBlock(&m.opts, m.todos)
}
