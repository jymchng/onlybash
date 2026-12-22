package server

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// openPostgres is a store in a schema of the test's own, in the database
// ONLYBASH_TEST_DB_URL names; without one the test is skipped.
func openPostgres(t *testing.T) *store.Postgres {
	t.Helper()
	dsn := os.Getenv("ONLYBASH_TEST_DB_URL")
	if dsn == "" {
		t.Skip("ONLYBASH_TEST_DB_URL not set; skipping PostgreSQL tests")
	}
	ctx := context.Background()
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	schema := "onlybash_test_" + core.NewID("")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	st, err := store.OpenPostgres(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// A schedule on PostgreSQL: the slots missed while no server ran are one
// run, the next slot runs on time, and the record says so.
func TestSchedulePostgres(t *testing.T) {
	w := newHarnessWith(t, okProvider, Options{Store: openPostgres(t)})
	id := w.schedule(core.ScheduleRequest{Name: "deps", EverySeconds: 3600, MaxTurns: 7})
	w.clock.Advance(10*time.Hour + 10*time.Minute)
	w.srv.schedules.start()
	w.clock.Advance(0)
	run := w.settled(id)
	s := w.get(id)
	if len(s.Runs) != 1 || run.Outcome != core.ScheduleRunCompleted || run.Missed != 10 || !s.NextAt.Equal(s.CreatedAt.Add(11*time.Hour)) {
		t.Fatalf("runs %+v next %v", s.Runs, s.NextAt)
	}
	w.clock.Advance(50 * time.Minute)
	run = w.settled(id)
	if s := w.get(id); len(s.Runs) != 2 || run.Outcome != core.ScheduleRunCompleted || run.Missed != 0 {
		t.Fatalf("runs %+v", s.Runs)
	}
}

// The next turn hears of calls a crashed server left, on PostgreSQL too, and
// a task it left RUNNING resumes.
func TestCrashedTaskPostgres(t *testing.T) {
	st := openPostgres(t)
	w := newHarnessWith(t, okProvider, Options{Store: st})
	ctx := context.Background()
	sid := w.session(nil)
	first := w.mustSubmit(sid, "deploy", nil)
	waitTask(t, w.srv, first)
	// As a killed server leaves it: running, with a call that never ended.
	now := core.Now()
	lost := &core.Task{ID: core.NewID(core.PrefixTask), AgentID: w.agent.ID, SessionID: sid, Input: "deploy again", State: core.TaskRunning,
		Execution: core.DefaultExecutionConfig(), Metadata: map[string]string{}, Version: 1, CreatedAt: now}
	if err := st.CreateTask(ctx, lost); err != nil {
		t.Fatal(err)
	}
	for _, e := range []core.Event{
		{Type: "task.started", Data: map[string]any{}},
		{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "summary": "make deploy", "args": map[string]any{"command": "make deploy"}}},
	} {
		e.ID, e.TaskID, e.SessionID, e.At = core.NewID(core.PrefixEvent), lost.ID, sid, core.Now()
		if err := st.AppendEvent(ctx, &e); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := st.GetSession(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	if calls, err := w.srv.executor.interruptedCalls(ctx, sess, lost.ID); err != nil || len(calls) != 1 {
		t.Fatalf("interrupted calls %+v %v", calls, err)
	}
	if err := w.srv.executor.Run(ctx, lost.ID); err != nil {
		t.Fatal(err)
	}
	if got := waitTask(t, w.srv, lost.ID); got.State != core.TaskCompleted {
		t.Fatalf("%s %q", got.State, got.Error)
	}
}
