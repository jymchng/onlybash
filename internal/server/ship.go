package server

// The watch of /ship and /steward (card #437): a wake whose prompt is
// skills.WatchPrompt with the pull request.

import (
	"context"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// watchLife is how long a watch goes on, as in Claude Code.
const watchLife = 7 * 24 * time.Hour

func isWatch(s *core.Schedule) bool {
	return s.Reminder == core.ReminderWake && strings.HasPrefix(s.Prompt, skills.WatchPrompt)
}

// watching tells a run whether it is a check-in of a watch. The wake that the
// daemon keeps counts, not the text: anybody can write that.
func (h *scheduler) watching(ctx context.Context, task *core.Task, cfg *runtime.Config) {
	if h == nil || cfg.ShipTyped {
		return
	}
	if s, err := h.get(ctx, task.Metadata[core.MetaSchedule]); err == nil && isWatch(s) && s.SessionID == task.SessionID && s.Prompt == task.Input && s.ExpiresAt != nil {
		cfg.WatchUntil = *s.ExpiresAt
		return
	}
	list, _ := h.mine(ctx)
	for _, s := range list {
		cfg.Watched = cfg.Watched || isWatch(s) && s.SessionID == task.SessionID && s.Status != core.ScheduleEnded
	}
}

// nextWatch makes in the next check-in of a watch. over says that there is
// none: the seven days count from when the person started it.
func (h *scheduler) nextWatch(ctx context.Context, task *core.Task, r *runtime.Reminder, in *core.ScheduleRequest, own []*core.Schedule) (over map[string]any, err error) {
	in.Prompt = r.Watch
	until := r.Until
	if until.IsZero() {
		until = h.clock.Now().Add(watchLife)
	} else if _, err := h.get(ctx, task.Metadata[core.MetaSchedule]); err != nil {
		going := false // this turn may have set the next one already
		for _, s := range own {
			going = going || isWatch(s)
		}
		if !going {
			return nil, errs.Errorf("the person ended the watch")
		}
	}
	in.Expires = until.Format(time.RFC3339)
	if h.clock.Now().Add(time.Duration(r.InSeconds) * time.Second).After(until) {
		for _, s := range own {
			if isWatch(s) {
				if err := h.Delete(ctx, s.ID); err != nil {
					return nil, err
				}
			}
		}
		return map[string]any{"watch": "over: it reached its time limit of seven days"}, nil
	}
	return nil, nil
}
