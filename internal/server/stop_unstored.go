package server

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// stopUnstored stops a run of this process whose task the store would not mark
// as cancelled, and has the store do so later. It is false for a task that does
// not run here: nothing is stopped then.
func (e *Executor) stopUnstored(taskID string) bool {
	if !e.active(taskID) {
		return false
	}
	e.Cancel(taskID)
	e.stopsWait.Add(1)
	go func() {
		defer e.stopsWait.Add(-1)
		wait := 500 * time.Millisecond
		for {
			t := time.NewTimer(wait)
			select {
			case <-e.stopsCtx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			ctx, cancel := context.WithTimeout(e.stopsCtx, 10*time.Second)
			err := e.markCancelled(ctx, taskID)
			cancel()
			if err == nil {
				return
			}
			slog.Warn("store that a turn was stopped; trying again", "task_id", taskID, "err", err)
			wait = min(2*wait, 30*time.Second)
		}
	}()
	return true
}

// markCancelled stores that a task was cancelled, unless it ended otherwise or
// is gone.
func (e *Executor) markCancelled(ctx context.Context, taskID string) error {
	for {
		task, err := e.srv.Store.GetTask(ctx, taskID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if task.State.Terminal() {
			return nil
		}
		now := core.Now()
		task.FinishedAt = &now
		err = e.transition(ctx, task, core.TaskCancelled)
		if errors.Is(err, store.ErrConflict) && ctx.Err() == nil {
			continue
		}
		return err
	}
}
