package server

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/store"
)

// leaseKeeper renews the leases of every run of this server, all in one
// statement where the store can: one for each run was more than a slow
// database answered in time when hundreds ran (card #514).
type leaseKeeper struct {
	mu   sync.Mutex
	held map[string]string // the task, by owner
	on   bool
}

// keep renews owner's lease of a task until drop.
func (k *leaseKeeper) keep(st store.TaskLeaseStore, task, owner string, ttl time.Duration) (drop func()) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.held == nil {
		k.held = map[string]string{}
	}
	k.held[owner] = task
	if !k.on {
		k.on = true
		go k.renew(st, ttl)
	}
	return func() { k.forget(owner) }
}

func (k *leaseKeeper) forget(owners ...string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, o := range owners {
		delete(k.held, o)
	}
}

// renew runs until there is nothing to renew. A lease taken just after a round
// is renewed in the next one, long before it lapses.
func (k *leaseKeeper) renew(st store.TaskLeaseStore, ttl time.Duration) {
	every := max(ttl/3, time.Millisecond)
	t := time.NewTicker(every)
	defer t.Stop()
	for range t.C {
		k.mu.Lock()
		held := maps.Clone(k.held)
		if len(held) == 0 {
			k.on = false
			k.mu.Unlock()
			return
		}
		k.mu.Unlock()
		// Bounded, so a hung connection does not use up the lease.
		ctx, done := context.WithTimeout(context.Background(), every)
		lost, err := renewLeases(ctx, st, held, ttl)
		done()
		if err != nil {
			slog.Warn("renew the leases of the tasks that run", "tasks", len(held), "err", err)
		}
		for _, owner := range lost { // another server has it, or it was deleted
			slog.Warn("a task's lease is lost", "task_id", held[owner])
		}
		k.forget(lost...)
	}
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
