package api

import (
	"context"
	"net/http"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

const (
	// sseEndGrace is how long a stream waits for the last event of a task that
	// has just ended: the state is saved before the event that tells of it.
	sseEndGrace = 2 * time.Second
	// sseEndMost is how long while this server still has events of the task to
	// store, which it does later when it has much to do.
	sseEndMost = 30 * time.Second
)

func endsTask(ev *core.Event) bool {
	return ev.Type == "task.completed" || ev.Type == "task.failed" || ev.Type == "task.cancelled"
}

// streamEnd writes what is left of a finished task, up to its last event. When
// that does not come (a server that was killed between the state and the
// event), the stream says itself how the task ended, so a client never has to
// guess whether it lost the connection.
func (s *Server) streamEnd(ctx context.Context, sw *sseWriter, flusher http.Flusher, task *core.Task, lastSeq int64) {
	lastSeq = s.replayEvents(ctx, sw, flusher, task.ID, lastSeq)
	if task.FinishedAt != nil {
		began := time.Now()
		for !sw.ended && ctx.Err() == nil {
			pending := s.EventsPending != nil && s.EventsPending(task.ID)
			if time.Since(*task.FinishedAt) > sseEndGrace && !pending || time.Since(began) > sseEndMost {
				break
			}
			s.awaitEvent(ctx, task.ID, lastSeq)
			lastSeq = s.replayEvents(ctx, sw, flusher, task.ID, lastSeq)
		}
	}
	if sw.ended || ctx.Err() != nil {
		return
	}
	// A client that has the last event already gets nothing twice, and one that
	// lacks others is not told that this is the end.
	left, err := s.deps.Store.ListEvents(ctx, task.ID, max(0, lastSeq-1), 0)
	if err != nil {
		return
	}
	for _, ev := range left {
		if ev.Seq > lastSeq || endsTask(ev) {
			return
		}
	}
	if end := endOf(task, lastSeq+1); sw.event(end.Seq, end) == nil {
		_ = sw.flush()
		flusher.Flush()
	}
}

// awaitEvent waits a moment for the next event of a task.
func (s *Server) awaitEvent(ctx context.Context, taskID string, after int64) {
	ctx, cancel := context.WithTimeout(ctx, sseEndGrace/4)
	defer cancel()
	if n, ok := s.deps.Store.(store.EventNotifier); ok {
		if _, err := n.WaitEvents(ctx, taskID, after, 1); err == nil {
			return
		}
	}
	<-ctx.Done() // the store cannot tell
}

// endOf is the last event of a finished task as its state has it. It is not in
// the log; seq is the next one there, since clients pass over what they have.
func endOf(task *core.Task, seq int64) *core.Event {
	ev := &core.Event{ID: "end_" + task.ID, At: core.Now(), Seq: seq, TaskID: task.ID, SessionID: task.SessionID, Type: "task.completed", Data: map[string]any{"from_state": true}}
	switch task.State {
	case core.TaskCompleted:
		ev.Data["output"] = task.Result
	case core.TaskCancelled:
		ev.Type = "task.cancelled"
	default:
		ev.Type, ev.Data["error"] = "task.failed", task.Error
	}
	if task.FinishedAt != nil {
		ev.At = *task.FinishedAt
	}
	return ev
}
