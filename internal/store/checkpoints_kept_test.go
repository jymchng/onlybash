package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// A long turn saves a checkpoint after each call of the model. The store keeps
// the newest of each task (card #500).
func TestOnlyNewCheckpointsAreKept(t *testing.T) {
	ctx, m, at := context.Background(), NewMemory(), core.Now()
	put := func(m *Memory, task string, n int) {
		t.Helper()
		c := &core.Checkpoint{ID: fmt.Sprintf("%s-%03d", task, n), TaskID: task, SessionID: "ses", Turn: n, CreatedAt: at.Add(time.Duration(n) * time.Second)}
		if err := m.PutCheckpoint(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	for n := range 500 {
		put(m, "tsk_long", n)
	}
	put(m, "tsk_short", 1)
	all, err := m.ListCheckpoints(ctx, "ses", 0)
	if err != nil || len(all) != 21 || all[0].Turn != 499 || all[19].Turn != 480 {
		t.Fatalf("%d checkpoints, %v", len(all), err)
	}
	if last, err := m.LatestCheckpoint(ctx, "ses"); err != nil || last.Turn != 499 {
		t.Fatalf("the latest: %+v, %v", last, err)
	}
}

// So it does with a state file that has more, and after the next ones.
func TestCheckpointsOfAnOlderStateFile(t *testing.T) {
	withJournal(t)
	ctx, dir, at := context.Background(), t.TempDir(), core.Now()
	one := func(n int) *core.Checkpoint {
		return &core.Checkpoint{ID: fmt.Sprintf("ckpt_%03d", n), TaskID: "tsk", SessionID: "ses", Turn: n, CreatedAt: at.Add(time.Duration(n) * time.Second)}
	}
	check := func(m *Memory, last int) {
		t.Helper()
		all, err := m.ListCheckpoints(ctx, "ses", 0)
		if err != nil || len(all) != 20 || all[0].Turn != last || all[19].Turn != last-19 {
			t.Fatalf("%d checkpoints, %v", len(all), err)
		}
	}
	m := openJournaled(t, dir)
	addTurn(t, m, 1)
	for n := range 100 {
		m.checkpoints[one(n).ID] = one(n)
	}
	save(t, m)
	m = openJournaled(t, dir)
	check(m, 99)
	for n := 100; n < 130; n++ {
		if err := m.PutCheckpoint(ctx, one(n)); err != nil {
			t.Fatal(err)
		}
		addTurn(t, m, n)
		save(t, m)
	}
	check(m, 129)
	check(openJournaled(t, dir), 129)
}
