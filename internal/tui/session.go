package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// sessionLearnedMsg carries the session a task is bound to.
type sessionLearnedMsg struct{ taskID, sessionID string }

// learnSession reads the task once to discover its session. The executor
// creates the session asynchronously, so this retries briefly.
func (m *model) learnSession(taskID string) tea.Cmd {
	c := m.opts.Client
	if c == nil || taskID == "" {
		return nil
	}
	return func() tea.Msg {
		for attempt := 0; attempt < 20; attempt++ {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			task, err := c.GetTask(ctx, taskID)
			cancel()
			if err == nil && task.SessionID != "" {
				return sessionLearnedMsg{taskID: taskID, sessionID: task.SessionID}
			}
			time.Sleep(150 * time.Millisecond)
		}
		return sessionLearnedMsg{}
	}
}
