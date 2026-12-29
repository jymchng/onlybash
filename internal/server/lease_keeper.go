package server

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/store"
)

// leaseKeeper renews the leases of every run of this server, all in one
// statement where the store can: one for each run was more than a slow
// database answered in time when hundreds ran (card #514).
type leaseKeeper struct {
	mu   sync.Mutex
	held map[string]heldLease // by owner
	on   bool
}

type heldLease struct {
	task string
	lost func() // stops the run
}

// keep renews owner's lease of a task until drop. lost is called when the task is
// not this run's any more.
func (k *leaseKeeper) keep(st store.TaskLeaseStore, task, owner string, ttl time.Duration, lost func()) (drop func()) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.held == nil {
		k.held = map[string]heldLease{}
	}
	k.held[owner] = heldLease{task, lost}
	if !k.on {
		k.on = true
		go k.renew(st, ttl)
	}
	return func() { _, _ = k.forget(owner) }
}

func (k *leaseKeeper) forget(owner string) (lease heldLease, held bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	lease, held = k.held[owner]
	delete(k.held, owner)
	return lease, held
}

// renew runs until there is nothing to renew. A lease taken just after a round
// is renewed in the next one, long before it lapses.
func (k *leaseKeeper) renew(st store.TaskLeaseStore, ttl time.Duration) {
	every := max(ttl/3, time.Millisecond)
	t := time.NewTicker(every)
	defer t.Stop()
	for range t.C {
		k.mu.Lock()
		held := make(map[string]string, len(k.held))
		for owner, l := range k.held {
			held[owner] = l.task
		}
		if len(held) == 0 {
			k.on = false
			k.mu.Unlock()
			return
		}
		k.mu.Unlock()
		// Bounded, so a hung connection does not use up the lease.
		ctx, done := context.WithTimeout(context.Background(), every)
		lost, err := renewLeases(ctx, st, held, ttl)
		var gone []string
		for _, owner := range lost {
			if !k.again(ctx, st, held[owner], owner, ttl) {
				gone = append(gone, owner)
			}
		}
		done()
		if err != nil {
			slog.Warn("renew the leases of the tasks that run", "tasks", len(held), "err", err)
		}
		for _, owner := range gone { // another server has it, or it was deleted
			if l, held := k.forget(owner); held {
				slog.Warn("a turn is stopped here: its task is another server's now, or gone", "task_id", l.task)
				l.lost()
			}
		}
	}
}

// again takes a lease back that is nobody's: a database that took over from
// another one may lack the last seconds. It reports whether the run may go on.
func (k *leaseKeeper) again(ctx context.Context, st store.TaskLeaseStore, task, owner string, ttl time.Duration) bool {
	if err := st.ClaimTask(ctx, task, owner, ttl); err != nil {
		return !errors.Is(err, store.ErrConflict) && !errors.Is(err, store.ErrNotFound) // else the next round tells
	}
	t, err := st.(store.TaskStore).GetTask(ctx, task)
	k.mu.Lock()
	_, held := k.held[owner]
	k.mu.Unlock()
	if held && (err != nil || !t.State.Terminal()) {
		return true
	}
	_ = st.ReleaseTask(ctx, task, owner) // the run, or the task, has ended meanwhile
	return !held
}

func renewLeases(ctx context.Context, st store.TaskLeaseStore, held map[string]string, ttl time.Duration) (lost []string, err error) {
	if all, ok := st.(store.TaskClaimStore); ok {
		return all.RenewTasks(ctx, held, ttl)
	}
	for owner, task := range held {
		switch one := st.RenewTask(ctx, task, owner, ttl); {
		case errors.Is(one, store.ErrConflict), errors.Is(one, store.ErrNotFound):
			lost = append(lost, owner)
		case one != nil:
			err = one
		}
	}
	return lost, err
}
