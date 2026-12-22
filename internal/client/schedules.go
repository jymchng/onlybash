package client

import (
	"context"
	"net/url"

	"github.com/jymchng/onlybash/internal/core"
)

// CreateSchedule stores a schedule (PRD-063); with dryRun it only answers
// what would be stored.
func (c *Client) CreateSchedule(ctx context.Context, in core.ScheduleRequest, dryRun bool) (*core.ScheduleView, error) {
	path := "/v1/schedules"
	if dryRun {
		path += "?dry_run=true"
	}
	var out core.ScheduleView
	if err := c.do(ctx, "POST", path, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSchedules returns the daemon's schedules, oldest first.
func (c *Client) ListSchedules(ctx context.Context) ([]*core.ScheduleView, error) {
	var out struct {
		Schedules []*core.ScheduleView `json:"schedules"`
	}
	if err := c.do(ctx, "GET", "/v1/schedules", nil, &out); err != nil {
		return nil, err
	}
	return out.Schedules, nil
}

// GetSchedule returns one schedule.
func (c *Client) GetSchedule(ctx context.Context, id string) (*core.ScheduleView, error) {
	var out core.ScheduleView
	if err := c.do(ctx, "GET", "/v1/schedules/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ScheduleAction pauses, resumes or runs a schedule ("pause", "resume",
// "run").
func (c *Client) ScheduleAction(ctx context.Context, id, action string) (*core.ScheduleView, error) {
	var out core.ScheduleView
	if err := c.do(ctx, "POST", "/v1/schedules/"+url.PathEscape(id)+"/"+action, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteSchedule removes a schedule; the sessions it made stay.
func (c *Client) DeleteSchedule(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/v1/schedules/"+url.PathEscape(id), nil, nil)
}
