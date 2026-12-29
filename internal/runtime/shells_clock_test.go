package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/sandbox"
)

type waitsFor struct {
	sandbox.Executor
	end chan struct{}
}

func (w waitsFor) Exec(context.Context, sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	<-w.end
	return &sandbox.ExecResult{}, nil
}

// Card #493: how long a background command ran, and which came first, does not
// depend on the computer's clock, which may be set in between.
func TestShellTimesWhenTheClockIsSet(t *testing.T) {
	r := NewShells()
	first, second := waitsFor{end: make(chan struct{})}, waitsFor{end: make(chan struct{})}
	a := r.startWatched("ses", "tsk", "", "first", first, sandbox.ExecRequest{Command: "a"}, true, nil, "", 0)
	b := r.startWatched("ses", "tsk", "", "second", second, sandbox.ExecRequest{Command: "b"}, true, nil, "", 0)
	r.mu.Lock()
	// The clock goes back an hour before the second starts, and forward two
	// hours before it ends.
	b.info.StartedAt = b.info.StartedAt.Add(-time.Hour)
	r.mu.Unlock()
	check := func(when string) {
		t.Helper()
		list := r.List("ses")
		if len(list) != 2 || list[0].ID != a.info.ID {
			t.Fatalf("%s: the order is wrong: %+v", when, list)
		}
		for _, s := range list {
			if s.ElapsedMS < 0 || s.ElapsedMS > 60_000 {
				t.Errorf("%s: %s ran %d ms", when, s.Description, s.ElapsedMS)
			}
		}
	}
	check("running")
	close(first.end)
	close(second.end)
	<-a.done
	<-b.done
	r.mu.Lock()
	for _, sh := range []*shell{a, b} {
		early := sh.info.EndedAt.Add(-2 * r.keep)
		sh.info.EndedAt, sh.info.Notified = &early, true
	}
	r.prune()
	r.mu.Unlock()
	check("ended")
}
