package server

import (
	"context"

	"github.com/jymchng/onlybash/internal/core"
)

// asideOf is the conversation that a /btw or /recap was asked beside, "" for
// any other task. A copy answers it and is deleted then; what it cost belongs
// to the conversation, and to its budget.
func (e *Executor) asideOf(ctx context.Context, task *core.Task) string {
	id := task.Metadata[core.MetaAsideOf]
	if id == "" || task.ParentTaskID != "" || task.Metadata["no_session_persistence"] != "true" {
		return ""
	}
	if _, err := e.srv.Store.GetSession(ctx, id); err != nil {
		return ""
	}
	return id
}
