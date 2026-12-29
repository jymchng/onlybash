package api

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// unreadWait is how long a client that lost its connection has to come back.
const unreadWait = time.Minute

// unread ends the turns of onlybash -p whose client was killed: nobody reads
// what they do next. A client that can still say so stops them itself.
type unread struct {
	wait time.Duration // 0: unreadWait
	mu   sync.Mutex
	open map[string]int // streams of each such task
}

// reads notes that a client follows the events of task, until the returned
// function is called.
func (s *Server) reads(task *core.Task) (left func()) {
	if task.Metadata[core.MetaEndUnread] != "true" || task.ParentTaskID != "" {
		return func() {}
	}
	u := &s.unread
	u.add(task.ID, 1)
	return func() {
		if u.add(task.ID, -1) > 0 {
			return
		}
		wait := u.wait
		if wait == 0 {
			wait = unreadWait
		}
		time.AfterFunc(wait, func() {
			if u.add(task.ID, 0) == 0 {
				s.endUnread(task.ID)
			}
		})
	}
}

func (u *unread) add(id string, n int) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.open == nil {
		u.open = map[string]int{}
	}
	u.open[id] += n
	left := u.open[id]
	if left == 0 {
		delete(u.open, id)
	}
	return left
}

// endUnread stops a turn that still runs, with the subagents and background
// commands that it started, as the client does when it is stopped.
func (s *Server) endUnread(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	task, err := s.deps.Store.GetTask(ctx, id)
	if err != nil || task.State.Terminal() {
		return
	}
	if _, err := s.cancel(ctx, id, func() {}); err != nil && (errors.Is(err, core.ErrInvalidTransition) || s.StopUnstored == nil || !s.StopUnstored(id)) {
		slog.Warn("a turn whose client has gone was not stopped", "task_id", id, "err", err)
		return
	}
	slog.Info("a turn was stopped: the onlybash -p that started it has gone", "task_id", id)
	mine := map[string]bool{}
	for queue := []string{id}; len(queue) > 0; queue = queue[1:] {
		mine[queue[0]] = true
		kids, _ := s.deps.Store.ListTasks(ctx, store.TaskFilter{ParentTaskID: queue[0]})
		for _, k := range kids {
			if !k.State.Terminal() {
				_, _ = s.cancel(ctx, k.ID, func() {})
			}
			queue = append(queue, k.ID)
		}
	}
	if s.shells == nil {
		return
	}
	for _, sh := range s.shells.List(task.SessionID) {
		if sh.State == runtime.ShellRunning && mine[sh.TaskID] {
			_, _ = s.shells.Kill(sh.ID)
		}
	}
}
