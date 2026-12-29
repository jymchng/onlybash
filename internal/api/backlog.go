package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// More prompts than the server gets started are refused while nothing is done
// for them, and the client sends them again (card #514): in line here, all of
// them would wait longer and longer, those that run too.

const (
	// startsBehind is how long a prompt may take until its turn runs; when the
	// oldest takes longer, new ones are refused.
	startsBehind = 5 * time.Second
	// startsFew is how many may be on their way all the same: they are slow
	// for another reason than their number.
	startsFew = 16
	// startsRetryMS is the retry_after_ms of that refusal.
	startsRetryMS = 2000
)

// backlog is the prompts that were taken and whose turns do not run yet.
type backlog struct {
	mu   sync.Mutex
	next int64
	at   map[int64]time.Time
}

// enter notes a prompt, unless the server is behind with others.
func (b *backlog) enter(now time.Time) (done func(), ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.at) >= startsFew {
		for _, at := range b.at {
			if now.Sub(at) > startsBehind {
				return nil, false
			}
		}
	}
	return b.addLocked(now), true
}

// add notes one that is taken already.
func (b *backlog) add(now time.Time) (done func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.addLocked(now)
}

func (b *backlog) addLocked(now time.Time) func() {
	if b.at == nil {
		b.at = map[int64]time.Time{}
	}
	b.next++
	n := b.next
	b.at[n] = now
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.at, n)
	}
}

func refuseStart(w http.ResponseWriter) {
	refuseFor(w, startsRetryMS, "the server is behind with starting turns; nothing was done, try again shortly")
}

// unstartedAfter is when a task that no turn runs is given up. It is longer
// than any request or client still tries to start it.
const unstartedAfter = 15 * time.Minute

// CancelUnstarted cancels the tasks of requests that were told "try again" and
// never came again: the store had taken the task after all, and nobody starts
// it. Only tasks that a request with a key made can be left like that.
func (s *Server) CancelUnstarted(ctx context.Context, now time.Time) (cancelled int) {
	tasks, err := s.deps.Store.ListTasks(ctx, store.TaskFilter{State: core.TaskAccepted})
	if err != nil {
		slog.Warn("look for tasks that never started", "err", err)
		return 0
	}
	leases, _ := s.deps.Store.(store.TaskLeaseStore)
	for _, t := range tasks {
		if !strings.HasPrefix(t.ID, keyedTaskPrefix) || t.AcceptedAt == nil || now.Sub(*t.AcceptedAt) < unstartedAfter ||
			s.TaskActive != nil && s.TaskActive(t.ID) {
			continue
		}
		if leases != nil { // another server may run it
			owner := core.NewID("sweep_")
			if leases.ClaimTask(ctx, t.ID, owner, time.Minute) != nil {
				continue
			}
			defer leases.ReleaseTask(context.WithoutCancel(ctx), t.ID, owner)
		}
		prev, at := t.State, core.Now()
		next, err := prev.TransitionTo(core.TaskCancelled)
		if err != nil {
			continue
		}
		was := t.Version
		t.State, t.FinishedAt, t.Error = next, &at, "This turn never started: the server was too busy to take the request, and it did not come again."
		t.Version++
		if err := s.deps.Store.CompareAndSwapTask(ctx, t, prev, was); err != nil {
			continue
		}
		cancelled++
		_ = s.deps.Store.AppendEvent(ctx, &core.Event{
			ID: core.NewID(core.PrefixEvent), TaskID: t.ID, SessionID: t.SessionID, Type: "task.cancelled", At: at,
			Data: map[string]any{"error": t.Error},
		})
		s.PublishNotification(Notification{Type: "task.changed", TaskID: t.ID, SessionID: t.SessionID, AgentID: t.AgentID, State: string(t.State)})
	}
	return cancelled
}
