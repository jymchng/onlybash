package client

import (
	"context"
	"net/url"

	"github.com/jymchng/onlybash/internal/teamtask"
)

// TeamTasks returns the task list a conversation shares with its agents.
func (c *Client) TeamTasks(ctx context.Context, sessionID string) ([]*teamtask.Task, error) {
	var out struct {
		Tasks []*teamtask.Task `json:"tasks"`
	}
	err := c.do(ctx, "GET", "/v1/sessions/"+url.PathEscape(sessionID)+"/team-tasks", nil, &out)
	return out.Tasks, err
}
