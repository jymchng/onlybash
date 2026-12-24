package snapshot

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// session makes the folder a session's records go into.
func (e *env) session(name string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Join(e.data, "sessions", name), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

// patient lets a turn wait for the store as long as a slow machine needs to
// bring all of them there.
func patient(t *testing.T) {
	was := lockWait
	lockWait = 2 * time.Minute
	t.Cleanup(func() { lockWait = was })
}

// Turns of one project that start and end together share their snapshots, and
// each still has its own record and can be taken back.
func TestTurnsShareSnapshots(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a.txt": "one\n"})
	const turns = 12
	patient(t)
	ctx := context.Background()
	p, err := e.m.resolve(ctx, e.dir)
	if err != nil {
		t.Fatal(err)
	}
	s := e.m.store(p.Key)

	// together runs f for every turn while the store is taken, and lets go
	// once all of them wait for the same snapshot.
	together := func(f func(i int)) {
		t.Helper()
		if err := s.lock(ctx); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for i := range turns {
			wg.Go(func() { f(i) })
		}
		for deadline := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
			s.mu.Lock()
			waiting := 0
			if s.next != nil {
				waiting = len(s.next.turns)
			}
			s.mu.Unlock()
			if waiting == turns {
				break
			}
			if time.Now().After(deadline) {
				s.unlock()
				t.Fatalf("%d of %d turns wait for the snapshot", waiting, turns)
			}
		}
		s.unlock()
		wg.Wait()
	}
	count := func(verb string) (n int) {
		e.mu.Lock()
		defer e.mu.Unlock()
		for _, g := range e.gits {
			if g == verb {
				n++
			}
		}
		return n
	}

	began := make([]*Turn, turns)
	for i := range turns {
		e.session(fmt.Sprint("ses_", i))
	}
	together(func(i int) { began[i] = e.m.Begin(ctx, fmt.Sprint("ses_", i), "tsk", e.dir, true) })
	if err := os.WriteFile(filepath.Join(e.dir, "a.txt"), []byte("two\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	together(func(i int) { e.m.End(ctx, began[i]) })

	for verb, most := range map[string]int{"write-tree": 2, "update-ref": 2, "diff-tree": 2} {
		if n := count(verb); n > most {
			t.Errorf("git %s ran %d times for %d turns, want at most %d", verb, n, turns, most)
		}
	}
	for i := range turns {
		recs, _, err := e.m.Records(fmt.Sprint("ses_", i))
		if err != nil || len(recs) != 1 {
			t.Fatalf("records = %v, %v", recs, err)
		}
		r := recs[0]
		if r.Error != "" || r.Before == "" || r.After == "" || r.Before == r.After || r.Files != 1 || r.Insertions != 2 || r.Deletions != 1 {
			t.Errorf("turn %d: %+v", i, r)
		}
		if len(r.SharedWith) != turns-1 {
			t.Errorf("turn %d shares the project with %d turns", i, len(r.SharedWith))
		}
		for _, what := range []string{"before", "after"} {
			ref, _ := refName(fmt.Sprint("ses_", i), "tsk", what)
			if _, _, err := s.call(ctx, "", false, nil, nil, "rev-parse", "--verify", "--quiet", ref); err != nil {
				t.Errorf("turn %d has no ref for its %s: %v", i, what, err)
			}
		}
	}
}

// A turn that is cancelled while it takes the snapshot of others does not
// leave them without one, and one that waits can be cancelled.
func TestSharedSnapshotOutlivesItsLeader(t *testing.T) {
	e := newEnv(t)
	patient(t)
	e.repo(map[string]string{"a.txt": "one\n"})
	ctx := context.Background()
	p, err := e.m.resolve(ctx, e.dir)
	if err != nil {
		t.Fatal(err)
	}
	s := e.m.store(p.Key)
	if err := s.lock(ctx); err != nil {
		t.Fatal(err)
	}
	waiting := func(n int) {
		t.Helper()
		for deadline := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
			s.mu.Lock()
			ok := s.next != nil && len(s.next.turns) == n
			s.mu.Unlock()
			if ok {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("not %d turns waiting", n)
			}
		}
	}
	shoot := func(ctx context.Context, name string) (*turnShot, chan error) {
		shot, res := &turnShot{session: name, id: "tsk", what: "before"}, make(chan error, 1)
		go func() { res <- e.m.shoot(ctx, p, shot) }()
		return shot, res
	}
	leads, stopLeader := context.WithCancel(ctx)
	_, leader := shoot(leads, "ses_a")
	waiting(1)
	shot, waits := shoot(ctx, "ses_b")
	waiting(2)
	joins, stopJoiner := context.WithCancel(ctx)
	_, joiner := shoot(joins, "ses_c")
	waiting(3)

	stopJoiner()
	if err := <-joiner; err == nil {
		t.Error("the cancelled turn got a snapshot")
	}
	waiting(2)
	stopLeader()
	if err := <-leader; err == nil {
		t.Error("the cancelled leader got a snapshot")
	}
	waiting(1)
	s.unlock()
	if err := <-waits; err != nil || shot.st == nil || shot.st.Tree == "" {
		t.Errorf("the other turn: %v, %+v", err, shot.st)
	}
}
