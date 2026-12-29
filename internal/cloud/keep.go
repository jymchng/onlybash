package cloud

import (
	"context"
	"sync"
	"time"
)

// Keeper keeps credentials until they have to be renewed. It may be used by
// many turns at once: they share one search.
type Keeper[T comparable] struct {
	mu     sync.Mutex
	kept   T
	until  time.Time // zero: nothing is kept
	flight *flight[T]
}

// flight is a search for credentials that is under way.
type flight[T comparable] struct {
	done chan struct{}
	got  T
	err  error
}

// Get returns what is kept, or what find finds. The search goes on when ctx
// ends: a list of models waits less long than a cloud may take, and the next
// caller finds the result. again: do not use what is kept.
func (k *Keeper[T]) Get(ctx context.Context, again bool, find func() (got T, until time.Time, err error)) (T, error) {
	k.mu.Lock()
	if time.Now().Before(k.until) && !again {
		defer k.mu.Unlock()
		return k.kept, nil
	}
	f := k.flight
	if f == nil {
		f = &flight[T]{done: make(chan struct{})}
		k.flight = f
		go k.search(f, find)
	}
	k.mu.Unlock()
	select {
	case <-f.done:
		return f.got, f.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}

func (k *Keeper[T]) search(f *flight[T], find func() (T, time.Time, error)) {
	var until time.Time
	f.got, until, f.err = find()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.flight = nil
	if f.err == nil {
		k.kept, k.until = f.got, until
	}
	close(f.done)
}

// Forget drops used after the cloud refused them, so that the next request
// finds new ones. Others that were found meanwhile stay.
func (k *Keeper[T]) Forget(used T) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.kept == used {
		k.until = time.Time{}
	}
}
