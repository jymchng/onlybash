package server

import (
	"context"
	"log/slog"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// conversationPlans says of a subagent's run whether the conversation it works
// for is in plan mode, with a person there. The task at the top knows: a
// subagent always runs in the background, so its own task counts as
// unattended. Below an agent that is made to only read it is false. nil for a
// conversation's own run.
func (e *Executor) conversationPlans(ctx context.Context, task *core.Task, conversation string) func() bool {
	if task.ParentTaskID == "" {
		return nil
	}
	return func() bool {
		t := task
		for seen := map[string]bool{}; ; {
			if seen[t.ID] || t.Metadata[onlyReadsKey] == "true" {
				return false
			}
			if t.ParentTaskID == "" {
				break
			}
			seen[t.ID] = true
			above, err := e.srv.Store.GetTask(ctx, t.ParentTaskID)
			if err != nil {
				slog.Warn("plan mode: read the task above; only reading commands run", "task_id", t.ParentTaskID, "err", err)
				return false
			}
			t = above
		}
		if t.SessionID != conversation || t.Metadata[runtime.UnattendedKey] == "true" {
			return false
		}
		p, err := taskPermissionSettings(t)
		return err == nil && permissionModeWith(e, t, &core.Session{ID: t.SessionID}, p) == core.PermPlan
	}
}
