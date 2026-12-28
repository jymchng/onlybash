package server

import (
	"context"
	"log/slog"

	"github.com/jymchng/onlybash/internal/core"
)

// conversationPlans says of a subagent's run whether the conversation it works
// for is in plan mode by the task that started it (--permission-mode plan, or
// the setting), as nothing is kept of that for the session. nil for a
// conversation's own run.
func (e *Executor) conversationPlans(ctx context.Context, task *core.Task, conversation string) func() bool {
	if task.ParentTaskID == "" {
		return nil
	}
	return func() bool {
		t := task
		for seen := map[string]bool{}; t.ParentTaskID != ""; {
			if seen[t.ID] {
				return false
			}
			seen[t.ID] = true
			above, err := e.srv.Store.GetTask(ctx, t.ParentTaskID)
			if err != nil {
				slog.Warn("plan mode: read the task above; only reading commands run", "task_id", t.ParentTaskID, "err", err)
				return false
			}
			t = above
		}
		if t.SessionID != conversation {
			return false
		}
		p, err := taskPermissionSettings(t)
		return err == nil && permissionModeWith(e, t, nil, p) == core.PermPlan
	}
}
