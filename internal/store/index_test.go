package store

import (
	"context"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// TestMemoryIndexesMatchBruteForce applies random creates/updates/deletes and
// compares every indexed listing path against a brute-force reference.
func TestMemoryIndexesMatchBruteForce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()
	rng := rand.New(rand.NewSource(42))
	now := time.Unix(1_700_000_000, 0).UTC()

	mkSession := func(i int) *core.Session {
		return &core.Session{ID: fmt.Sprintf("ses_%02d", i), AgentID: fmt.Sprintf("agt_%d", i%3), Status: core.SessionRunning, CreatedAt: now.Add(time.Duration(i) * time.Second)}
	}
	mkTask := func(i int) *core.Task {
		parent := ""
		if i > 5 && i%2 == 0 {
			parent = fmt.Sprintf("tsk_%02d", i-5)
		}
		key := ""
		if i%4 == 0 {
			key = fmt.Sprintf("key_%d", i)
		}
		return &core.Task{ID: fmt.Sprintf("tsk_%02d", i), AgentID: fmt.Sprintf("agt_%d", i%3), SessionID: fmt.Sprintf("ses_%02d", i%5), ParentTaskID: parent, IdempotencyKey: key, State: core.TaskAccepted, CreatedAt: now.Add(time.Duration(i) * time.Second)}
	}
	for i := 0; i < 20; i++ {
		if i < 10 {
			must(t, m.CreateSession(ctx, mkSession(i)))
		}
		must(t, m.CreateTask(ctx, mkTask(i)))
	}
	// Event appends across tasks.
	for i := 0; i < 200; i++ {
		tid := fmt.Sprintf("tsk_%02d", rng.Intn(20))
		must(t, m.AppendEvent(ctx, &core.Event{TaskID: tid, Type: "tick", Data: map[string]any{"i": i}}))
	}
	// Random task updates via UpdateTask/CAS-ish (update just replaces).
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("tsk_%02d", rng.Intn(20))
		cur, err := m.GetTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		cur.State = core.TaskState([]string{"accepted", "running", "completed", "failed"}[rng.Intn(4)])
		cur.SessionID = fmt.Sprintf("ses_%02d", rng.Intn(10))
		must(t, m.UpdateTask(ctx, cur, cur.Version))
	}
	// Session updates and expiry.
	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("ses_%02d", rng.Intn(10))
		cur, err := m.GetSession(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		cur.Status = core.SessionStatus([]string{"running", "idle", "stopped", "offline"}[rng.Intn(4)])
		must(t, m.UpdateSession(ctx, cur, cur.Version))
	}
	expireAt := now.Add(time.Duration(1<<30) * time.Second)
	_, _ = m.ExpireSessions(ctx, expireAt)

	// Compare against a brute-force scan of stored maps.
	bruteTasks := func(match func(*core.Task) bool) []string {
		var out []string
		all, _ := m.ListTasks(ctx, TaskFilter{})
		for _, tk := range all {
			if match(tk) {
				out = append(out, tk.ID)
			}
		}
		return out
	}
	// For each session filter.
	for i := 0; i < 10; i++ {
		sid := fmt.Sprintf("ses_%02d", i)
		got, err := m.ListTasks(ctx, TaskFilter{SessionID: sid})
		if err != nil {
			t.Fatal(err)
		}
		want := bruteTasks(func(tk *core.Task) bool { return tk.SessionID == sid })
		if fmt.Sprint(taskIDs(got)) != fmt.Sprint(want) {
			t.Fatalf("session %s: got %v want %v", sid, taskIDs(got), want)
		}
	}
	for i := 0; i < 20; i++ {
		pid := fmt.Sprintf("tsk_%02d", i)
		got, err := m.ListSubagents(ctx, pid, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := bruteTasks(func(tk *core.Task) bool { return tk.ParentTaskID == pid })
		if fmt.Sprint(taskIDs(got)) != fmt.Sprint(want) {
			t.Fatalf("parent %s: got %v want %v", pid, taskIDs(got), want)
		}
		// limit respected
		lim, _ := m.ListSubagents(ctx, pid, 1)
		if len(want) > 0 && len(lim) != 1 {
			t.Fatalf("parent %s limit=1 got %d", pid, len(lim))
		}
	}
	// Idempotency lookup.
	for i := 0; i < 20; i++ {
		key := fmt.Sprintf("key_%d", i)
		got, err := m.FindTaskByIdempotencyKey(ctx, key)
		has := false
		all, _ := m.ListTasks(ctx, TaskFilter{})
		for _, tk := range all {
			if tk.IdempotencyKey == key {
				has = true
				if err == nil && got.ID != tk.ID {
					t.Fatalf("key %s: got %s want %s", key, got.ID, tk.ID)
				}
			}
		}
		if has != (err == nil) {
			t.Fatalf("key %s: found=%v err=%v", key, err == nil, err)
		}
	}
	// Events: compare ListEvents against scanning all events for every task.
	for i := 0; i < 20; i++ {
		tid := fmt.Sprintf("tsk_%02d", i)
		m.mu.RLock()
		var all []*core.Event
		for _, e := range m.events {
			if e.TaskID == tid {
				all = append(all, e)
			}
		}
		m.mu.RUnlock()
		if len(all) == 0 {
			continue
		}
		after := all[len(all)/2].Seq
		got, err := m.ListEvents(ctx, tid, after, 5)
		if err != nil {
			t.Fatal(err)
		}
		var want []int64
		for _, e := range all {
			if e.Seq > after && len(want) < 5 {
				want = append(want, e.Seq)
			}
		}
		var gotSeq []int64
		for _, e := range got {
			gotSeq = append(gotSeq, e.Seq)
		}
		if fmt.Sprint(gotSeq) != fmt.Sprint(want) {
			t.Fatalf("events %s after %d: got %v want %v", tid, after, gotSeq, want)
		}
	}
	// Purge must clear indexes cleanly.
	purgedTasks, _ := m.ListTasks(ctx, TaskFilter{SessionID: "ses_00"})
	if _, err := m.PurgeSession(ctx, "ses_00"); err != nil {
		t.Fatal(err)
	}
	for _, pt := range purgedTasks {
		if evs, _ := m.ListEvents(ctx, pt.ID, 0, 0); len(evs) != 0 {
			t.Fatalf("purged task %s events remain: %d", pt.ID, len(evs))
		}
		if _, err := m.GetTask(ctx, pt.ID); err == nil {
			t.Fatalf("purged task %s still exists", pt.ID)
		}
	}
	for _, sub := range purgedTasks {
		if kids, _ := m.ListSubagents(ctx, sub.ID, 0); len(kids) != 0 {
			t.Fatalf("purged task %s subagents remain: %d", sub.ID, len(kids))
		}
	}
	all, _ := m.ListTasks(ctx, TaskFilter{})
	if len(all) != len(m.tasks) {
		t.Fatalf("task index drift after purge: list=%d map=%d", len(all), len(m.tasks))
	}
}

func taskIDs(ts []*core.Task) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.ID
	}
	return out
}
