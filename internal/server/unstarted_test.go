package server

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Two servers look for tasks that never started. The one whose turn another
// server is just taking up stays; each of the others is cancelled once; and one
// whose holder died is cancelled when its lease has lapsed.
func TestTasksThatNeverStartedAreCancelledOncePostgres(t *testing.T) {
	dsn := postgresURL(t)
	a, b := openPostgresAt(t, dsn), openPostgresAt(t, dsn)
	wa, wb := newHarnessWith(t, okProvider, Options{Store: a}), newHarnessWith(t, okProvider, Options{Store: b})
	ctx, old := context.Background(), time.Now().Add(-time.Hour)
	var free []string
	add := func(name string) string {
		task := &core.Task{ID: "tsk_k" + name, AgentID: wa.agent.ID, SessionID: "ses_" + name, Input: "hello", State: core.TaskAccepted,
			Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: old, AcceptedAt: &old}
		if err := a.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	for _, name := range strings.Split("abcdefghijklmnopqrst", "") {
		free = append(free, add("free_"+name))
	}
	held, died := add("held"), add("died")
	if err := b.ClaimTask(ctx, held, "run_elsewhere", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := b.ClaimTask(ctx, died, "run_dead", 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	both := func() int {
		var wg sync.WaitGroup
		n := make([]int, 2)
		for i, w := range []*wakeHarness{wa, wb} {
			wg.Go(func() { n[i] = w.srv.API.CancelUnstarted(ctx, time.Now()) })
		}
		wg.Wait()
		return n[0] + n[1]
	}
	if n := both(); n != len(free) {
		t.Errorf("%d cancelled of %d that nobody holds", n, len(free))
	}
	check := func(id string, state core.TaskState, cancels int) {
		t.Helper()
		got, err := a.GetTask(ctx, id)
		if err != nil || got.State != state {
			t.Fatalf("%s: %v %v, want %s", id, got, err, state)
		}
		if e := ends(t, a, id); len(e) != cancels {
			t.Errorf("%s: %d ends, want %d", id, len(e), cancels)
		}
	}
	for _, id := range free {
		check(id, core.TaskCancelled, 1)
	}
	check(held, core.TaskAccepted, 0)
	check(died, core.TaskAccepted, 0)
	// The sweep let go of nothing that is another's.
	if err := a.ClaimTask(ctx, held, "run_third", time.Minute); err == nil {
		t.Error("the other server lost its lease")
	}
	time.Sleep(1700 * time.Millisecond)
	if n := both(); n != 1 {
		t.Errorf("%d cancelled after the lease of a dead server lapsed, want 1", n)
	}
	check(died, core.TaskCancelled, 1)
	check(held, core.TaskAccepted, 0)
}
