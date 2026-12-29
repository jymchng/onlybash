package snapshot

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"time"
)

// batch is one snapshot for every turn that asked for one before it began.
// The turns of a script or of many agents start and end together in one
// project: taken one after the other, each with its own git commands, most of
// their snapshots would give up waiting (lockWait).
type batch struct {
	p    *project
	done chan struct{} // closed when all below is final

	turns     []*turnShot // guarded by the store's mu until the snapshot begins
	err       error       // why there is no snapshot
	cancelled bool        // the turn that took it was cancelled, no other
}

// turnShot is what one turn wants of a snapshot, and what it got.
type turnShot struct {
	_           [0]func()
	session, id string
	what        string    // the ref: "before" or "after"
	before      string    // the tree to compare with, for "after"
	over        time.Time // when the turn stopped changing files, by fileClock, for "after"

	st    *state
	err   error
	stats changeStats
	late  []string // changed after over
}

type changeStats struct{ files, insertions, deletions int }

// shoot takes a snapshot for a turn and keeps it. One that is asked for while
// another of the same project waits to begin is the same one: it shows the
// files as they were after every turn that shares it asked.
func (m *Manager) shoot(ctx context.Context, p *project, t *turnShot) error {
	s := m.store(p.Key)
	for {
		s.mu.Lock()
		b := s.next
		if b == nil || !b.p.same(p) {
			b = &batch{p: p, done: make(chan struct{}), turns: []*turnShot{t}}
			s.next = b
			s.mu.Unlock()
			m.lead(ctx, s, b)
			if b.err != nil {
				return b.err
			}
			return t.err
		}
		b.turns = append(b.turns, t)
		s.mu.Unlock()
		select {
		case <-b.done:
		case <-ctx.Done():
			if s.leave(b, t) {
				return ctx.Err()
			}
			<-b.done // it is under way
		}
		if b.err == nil {
			return t.err
		}
		if !b.cancelled {
			return b.err
		}
	}
}

// lead takes the snapshot of a batch.
func (m *Manager) lead(ctx context.Context, s *store, b *batch) {
	_, err := m.snap(ctx, b.p, m.limits.Time, false, func(s *store, st *state) error {
		b.keep(context.WithoutCancel(ctx), s, st)
		return nil
	})
	s.mu.Lock()
	if s.next == b { // it never began
		s.next = nil
	}
	s.mu.Unlock()
	b.err, b.cancelled = err, err != nil && ctx.Err() != nil
	close(b.done)
}

// begins closes the waiting batch: who asks from now on may have changed
// files that this snapshot does not see. The caller holds the store.
func (s *store) begins() {
	s.mu.Lock()
	s.next = nil
	s.mu.Unlock()
}

// leave takes a turn out of a batch that did not begin.
func (s *store) leave(b *batch, t *turnShot) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.next != b {
		return false
	}
	b.turns = slices.DeleteFunc(b.turns, func(o *turnShot) bool { return o == t })
	return true
}

// keep gives every turn of the batch its refs and its numbers.
func (b *batch) keep(ctx context.Context, s *store, st *state) {
	if len(b.turns) == 1 || !s.keepAll(ctx, b.turns, st) {
		for _, t := range b.turns {
			t.err = s.keep(ctx, t.session, t.id, t.what, st)
		}
	}
	type result struct {
		changeStats
		files map[string]change
		err   error
	}
	var now time.Time
	since := map[string]result{} // turns that began together changed the same
	for _, t := range b.turns {
		if t.err != nil {
			continue
		}
		own := *st // its record appends to these
		own.Skipped, own.Nested = slices.Clone(st.Skipped), slices.Clone(st.Nested)
		if t.st = &own; t.before == "" {
			continue
		}
		r, ok := since[t.before]
		if !ok {
			if r.files, r.err = s.diff(ctx, b.p, t.before, st.Tree); len(r.files) > 0 {
				cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
				r.changeStats.files = len(r.files)
				r.insertions, r.deletions = s.lineCounts(cctx, b.p, t.before, st.Tree)
				cancel()
			}
			since[t.before] = r
		}
		t.stats, t.err = r.changeStats, r.err
		if len(r.files) > 0 && !t.over.IsZero() {
			if now.IsZero() {
				now = s.m.fileClock()
			}
			t.late = changedAfter(b.p.Root, r.files, t.over, now)
		}
	}
}

// keepAll is keep for many turns with one git command. False means that it
// did nothing: each is to be kept by itself, to say what is wrong with it.
func (s *store) keepAll(ctx context.Context, turns []*turnShot, st *state) bool {
	var refs strings.Builder
	for _, t := range turns {
		for name, oid := range st.refs(t.what) {
			ref, err := refName(t.session, t.id, name)
			if err != nil {
				return false
			}
			refs.WriteString("update " + ref + " " + oid + "\n")
		}
	}
	_, _, err := s.m.run(ctx, gitCall{dir: s.path, args: []string{"--git-dir=" + s.path, "update-ref", "--stdin"}, stdin: strings.NewReader(refs.String())})
	return err == nil
}

// same reports whether a snapshot of o is one of p too.
func (p *project) same(o *project) bool {
	return p.Dir == o.Dir && p.Root == o.Root && p.Prefix == o.Prefix && p.objects == o.objects &&
		p.format == o.format && p.head == o.head && bytes.Equal(p.excludes, o.excludes)
}
