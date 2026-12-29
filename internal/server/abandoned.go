package server

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// A server that dies, or whose way to the database is cut, leaves turns behind
// that nobody runs: they stayed RUNNING for ever (card #530). Each server on the
// database looks for them.

// abandonedAfter is how many times the length of a lease a task must have had
// none, while this server looked, until its turn is given up: 5 minutes. A server
// that comes back earlier goes on with the turn. When the database itself was away,
// all of them renew their leases long before.
const abandonedAfter = 10

// errLost ends a turn here whose task is another server's.
var errLost = errors.New("another server on this database has this task now")

func (e *Executor) isLost(taskID string) bool {
	_, lost := e.lost.Load(taskID)
	return lost
}

func (s *Server) leaseTTL() time.Duration {
	if s.Config != nil && s.Config.LeaseTTL > 0 {
		return s.Config.LeaseTTL
	}
	return 30 * time.Second
}

// abandoned is a task seen without a lease.
type abandoned struct {
	lease string
	since time.Time
}

// watchAbandoned ends the turns that nobody runs, until the server closes.
func (s *Server) watchAbandoned() {
	st, ok := s.Store.(store.AbandonedTaskStore)
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done, ttl := make(chan struct{}), s.leaseTTL()
	s.closers = append(s.closers, func() error { cancel(); <-done; return nil })
	go func() {
		defer close(done)
		seen := map[string]abandoned{}
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(ttl):
			}
			seen = s.endAbandoned(ctx, st, seen, time.Now(), abandonedAfter*ttl)
		}
	}()
}

// endAbandoned looks once. It ends the tasks that were in seen for as long as
// after, with the same lease, and returns the others.
func (s *Server) endAbandoned(ctx context.Context, st store.AbandonedTaskStore, seen map[string]abandoned, now time.Time, after time.Duration) map[string]abandoned {
	lctx, stop := context.WithTimeout(ctx, max(after/abandonedAfter, time.Second))
	defer stop()
	found, err := st.AbandonedTasks(lctx)
	if err != nil {
		if ctx.Err() == nil {
			s.Logger.Warn("look for turns that nobody runs", "err", err)
		}
		// While the database is away nobody can renew a lease: counted again.
		return map[string]abandoned{}
	}
	next := make(map[string]abandoned, len(found))
	for id, lease := range found {
		a, ok := seen[id]
		if !ok || a.lease != lease {
			a = abandoned{lease, now}
		}
		if s.executor.active(id) || now.Sub(a.since) < after {
			next[id] = a
			continue
		}
		s.endOne(ctx, st, id, after)
	}
	return next
}

func (s *Server) endOne(ctx context.Context, st store.AbandonedTaskStore, id string, after time.Duration) {
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	owner := core.NewID("sweep_")
	if st.ClaimTask(ctx, id, owner, time.Minute) != nil {
		return // another server was quicker, or it came back
	}
	defer func() { _ = st.ReleaseTask(context.WithoutCancel(ctx), id, owner) }()
	t, err := s.Store.GetTask(ctx, id)
	if err != nil || t.State.Terminal() {
		return
	}
	why := "The OnlyBash server that ran this turn stopped, or did not reach the database for " + minutes(after) + "."
	s.executor.failWith(ctx, t, errors.New(core.InterruptedText(why, "")), map[string]any{core.EventInterrupted: true})
}

func minutes(d time.Duration) string {
	if d >= time.Minute {
		return strconv.Itoa(int(d/time.Minute)) + " minutes"
	}
	return d.String()
}
