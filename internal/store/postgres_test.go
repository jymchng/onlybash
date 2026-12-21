package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/jymchng/onlybash/internal/core"
)

// openTestPostgres opens the database named by ONLYBASH_TEST_DB_URL inside a
// private schema so tests can run in parallel. Tests skip when the variable is
// unset.
func openTestPostgres(t *testing.T) *Postgres {
	t.Helper()
	dsn := os.Getenv("ONLYBASH_TEST_DB_URL")
	if dsn == "" {
		t.Skip("ONLYBASH_TEST_DB_URL not set; skipping PostgreSQL tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	schema := "onlybash_test_" + core.NewID("")
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open admin connection: %v", err)
	}
	if err := admin.PingContext(ctx); err != nil {
		admin.Close()
		t.Fatalf("ping admin connection: %v", err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatalf("create schema: %v", err)
	}
	admin.Close()

	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	p, err := OpenPostgres(ctx, dsn+sep+"search_path="+schema)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() {
		_, _ = p.db.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		p.Close()
	})
	return p
}

func TestPostgresAgentCRUD(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()

	a := testAgent("agt_pg_1")
	if err := p.CreateAgent(ctx, a); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := p.CreateAgent(ctx, a); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate create = %v, want ErrConflict", err)
	}

	got, err := p.GetAgent(ctx, "agt_pg_1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "research" || got.Labels["team"] != "infra" {
		t.Fatalf("agent = %+v", got)
	}

	upd := testAgent("agt_pg_1")
	upd.Description = "updated"
	if err := p.UpdateAgent(ctx, upd, 0); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := p.UpdateAgent(ctx, upd, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale update = %v, want ErrConflict", err)
	}
	if err := p.UpdateAgent(ctx, testAgent("agt_missing"), 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing = %v, want ErrNotFound", err)
	}

	got, _ = p.GetAgent(ctx, "agt_pg_1")
	if got.Description != "updated" || got.Version != 1 {
		t.Fatalf("after update = %+v", got)
	}

	if err := p.DeleteAgent(ctx, "agt_pg_1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := p.GetAgent(ctx, "agt_pg_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete = %v, want ErrNotFound", err)
	}
	if err := p.DeleteAgent(ctx, "agt_pg_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice = %v, want ErrNotFound", err)
	}
}

func TestPostgresListFilters(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()

	for i, a := range []*core.Agent{
		{ID: "agt_1", Name: "alpha", Labels: map[string]string{"team": "a"}, CreatedAt: time.Unix(1, 0).UTC()},
		{ID: "agt_2", Name: "alpha", Labels: map[string]string{"team": "b"}, CreatedAt: time.Unix(2, 0).UTC()},
		{ID: "agt_3", Name: "beta", Labels: map[string]string{"team": "a"}, CreatedAt: time.Unix(3, 0).UTC()},
	} {
		_ = i
		if err := p.CreateAgent(ctx, a); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name string
		f    AgentFilter
		want []string
	}{
		{"all", AgentFilter{}, []string{"agt_1", "agt_2", "agt_3"}},
		{"by name", AgentFilter{Name: "alpha"}, []string{"agt_1", "agt_2"}},
		{"by label", AgentFilter{Label: map[string]string{"team": "a"}}, []string{"agt_1", "agt_3"}},
		{"limit", AgentFilter{Limit: 2}, []string{"agt_1", "agt_2"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.ListAgents(ctx, tc.f)
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]string, len(got))
			for i, a := range got {
				ids[i] = a.ID
			}
			assertIDs(t, ids, tc.want)
		})
	}
}

func TestPostgresTaskCAS(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	if err := p.CreateTask(ctx, testTask("tsk_pg_1")); err != nil {
		t.Fatal(err)
	}

	if err := p.CompareAndSwapTask(ctx, testTask("tsk_pg_1"), core.TaskCreated, 5); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong version = %v, want ErrConflict", err)
	}
	if err := p.CompareAndSwapTask(ctx, testTask("tsk_pg_1"), core.TaskAccepted, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong state = %v, want ErrConflict", err)
	}
	next := testTask("tsk_pg_1")
	next.State = core.TaskAccepted
	if err := p.CompareAndSwapTask(ctx, next, core.TaskCreated, 0); err != nil {
		t.Fatalf("CAS: %v", err)
	}
	got, _ := p.GetTask(ctx, "tsk_pg_1")
	if got.State != core.TaskAccepted || got.Version != 1 {
		t.Fatalf("after CAS = %s/%d", got.State, got.Version)
	}
	if err := p.CompareAndSwapTask(ctx, testTask("tsk_missing"), core.TaskCreated, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing CAS = %v, want ErrNotFound", err)
	}

	// UpdateTask semantics.
	upd := testTask("tsk_pg_1")
	upd.State = core.TaskRunning
	if err := p.UpdateTask(ctx, upd, 1); err != nil {
		t.Fatalf("update task: %v", err)
	}
	if err := p.UpdateTask(ctx, upd, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale update task = %v, want ErrConflict", err)
	}
}

func TestPostgresCASConcurrent(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	if err := p.CreateTask(ctx, testTask("tsk_pg_cas")); err != nil {
		t.Fatal(err)
	}

	const workers = 8
	type result struct{ err error }
	results := make(chan result, workers)
	for i := 0; i < workers; i++ {
		go func() {
			task := testTask("tsk_pg_cas")
			task.State = core.TaskAccepted
			results <- result{err: p.CompareAndSwapTask(context.Background(), task, core.TaskCreated, 0)}
		}()
	}
	wins := 0
	for i := 0; i < workers; i++ {
		r := <-results
		switch {
		case r.err == nil:
			wins++
		case errors.Is(r.err, ErrConflict):
		default:
			t.Errorf("unexpected err: %v", r.err)
		}
	}
	if wins != 1 {
		t.Fatalf("wins = %d, want exactly 1", wins)
	}
}

func TestPostgresIdempotency(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()

	// Generous TTLs: under -race a round trip can take tens of milliseconds,
	// and an expired claim is legitimately re-claimable.
	first, err := p.ClaimIdempotency(ctx, "key-1", 500*time.Millisecond)
	if err != nil || !first {
		t.Fatalf("first = %v, %v", first, err)
	}
	second, err := p.ClaimIdempotency(ctx, "key-1", 500*time.Millisecond)
	if err != nil || second {
		t.Fatalf("second = %v, %v", second, err)
	}

	time.Sleep(600 * time.Millisecond)

	third, err := p.ClaimIdempotency(ctx, "key-1", time.Minute)
	if err != nil || !third {
		t.Fatalf("after expiry = %v, %v", third, err)
	}
}

func TestPostgresIdempotencyConcurrent(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)

	const workers = 8
	type result struct {
		claimed bool
		err     error
	}
	results := make(chan result, workers)
	for i := 0; i < workers; i++ {
		go func() {
			ok, err := p.ClaimIdempotency(context.Background(), "same", time.Minute)
			results <- result{claimed: ok, err: err}
		}()
	}
	wins := 0
	for i := 0; i < workers; i++ {
		r := <-results
		if r.err != nil {
			t.Errorf("claim: %v", r.err)
		}
		if r.claimed {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("wins = %d, want exactly 1", wins)
	}
}

func TestPostgresLeaseExpiry(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Millisecond)
	sessions := []*core.Session{
		{ID: "ses_live", AgentID: "agt_1", Status: core.SessionRunning, LeaseExpiry: now.Add(time.Hour), CreatedAt: now},
		{ID: "ses_dead", AgentID: "agt_1", Status: core.SessionRunning, LeaseExpiry: now.Add(-time.Hour), CreatedAt: now},
		{ID: "ses_offline", AgentID: "agt_1", Status: core.SessionOffline, LeaseExpiry: now.Add(-time.Hour), CreatedAt: now},
	}
	for _, s := range sessions {
		if err := p.CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}
	}

	expired, err := p.ExpireSessions(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, expired, []string{"ses_dead"})

	dead, _ := p.GetSession(ctx, "ses_dead")
	if dead.Status != core.SessionOffline {
		t.Fatalf("expired status = %s", dead.Status)
	}
	again, _ := p.ExpireSessions(ctx, now)
	if len(again) != 0 {
		t.Fatalf("second sweep = %v", again)
	}
}

func TestPostgresHeartbeat(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	if err := p.CreateSession(ctx, testSession("ses_hb", "agt_1")); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	if err := p.HeartbeatSession(ctx, "ses_hb", at, time.Minute); err != nil {
		t.Fatal(err)
	}
	got, _ := p.GetSession(ctx, "ses_hb")
	if !got.HeartbeatAt.Equal(at) || !got.LeaseExpiry.Equal(at.Add(time.Minute)) {
		t.Fatalf("heartbeat/lease = %v/%v", got.HeartbeatAt, got.LeaseExpiry)
	}
	if err := p.HeartbeatSession(ctx, "missing", at, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing heartbeat = %v", err)
	}
}

func TestPostgresSessionFilters(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	future := time.Now().UTC().Add(time.Hour)
	past := time.Now().UTC().Add(-time.Hour)
	sessions := []*core.Session{
		{ID: "ses_1", AgentID: "agt_1", MachineID: "m1", Status: core.SessionIdle, LeaseExpiry: future, CreatedAt: time.Unix(1, 0).UTC()},
		{ID: "ses_2", AgentID: "agt_1", MachineID: "m2", Status: core.SessionRunning, LeaseExpiry: future, CreatedAt: time.Unix(2, 0).UTC()},
		{ID: "ses_3", AgentID: "agt_2", MachineID: "m1", Status: core.SessionIdle, LeaseExpiry: past, SpawnedBy: &core.SpawnOrigin{SessionID: "ses_1", TaskID: "tsk_1"}, CreatedAt: time.Unix(3, 0).UTC()},
	}
	for _, s := range sessions {
		if err := p.CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name string
		f    SessionFilter
		want []string
	}{
		{"all", SessionFilter{}, []string{"ses_1", "ses_2", "ses_3"}},
		{"agent", SessionFilter{AgentID: "agt_1"}, []string{"ses_1", "ses_2"}},
		{"machine", SessionFilter{MachineID: "m1"}, []string{"ses_1", "ses_3"}},
		{"status", SessionFilter{Status: core.SessionIdle}, []string{"ses_1", "ses_3"}},
		{"alive", SessionFilter{AliveOnly: true}, []string{"ses_1", "ses_2"}},
		{"spawned_by", SessionFilter{SpawnedBy: "ses_1"}, []string{"ses_3"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.ListSessions(ctx, tc.f)
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]string, len(got))
			for i, s := range got {
				ids[i] = s.ID
			}
			assertIDs(t, ids, tc.want)
		})
	}
}

func TestPostgresTaskFilters(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	tasks := []*core.Task{
		{ID: "tsk_1", AgentID: "agt_1", SessionID: "ses_1", State: core.TaskCreated, CreatedAt: time.Unix(1, 0).UTC()},
		{ID: "tsk_2", AgentID: "agt_1", SessionID: "ses_2", State: core.TaskRunning, CreatedAt: time.Unix(2, 0).UTC()},
		{ID: "tsk_3", AgentID: "agt_2", SessionID: "ses_1", State: core.TaskCreated, CreatedAt: time.Unix(3, 0).UTC()},
	}
	for _, task := range tasks {
		if err := p.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name string
		f    TaskFilter
		want []string
	}{
		{"all", TaskFilter{}, []string{"tsk_1", "tsk_2", "tsk_3"}},
		{"agent", TaskFilter{AgentID: "agt_1"}, []string{"tsk_1", "tsk_2"}},
		{"session", TaskFilter{SessionID: "ses_1"}, []string{"tsk_1", "tsk_3"}},
		{"state", TaskFilter{State: core.TaskCreated}, []string{"tsk_1", "tsk_3"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.ListTasks(ctx, tc.f)
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]string, len(got))
			for i, task := range got {
				ids[i] = task.ID
			}
			assertIDs(t, ids, tc.want)
		})
	}
}

func TestPostgresEvents(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := p.AppendEvent(ctx, &core.Event{TaskID: "tsk_evt", Type: "turn.start"}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := p.ListEvents(ctx, "tsk_evt", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 {
		t.Fatalf("events = %d", len(events))
	}
	for i, e := range events {
		if e.Seq != int64(i+1) {
			t.Fatalf("seq = %d at %d", e.Seq, i)
		}
	}
	after, _ := p.ListEvents(ctx, "tsk_evt", 1, 0)
	if len(after) != 2 || after[0].Seq != 2 {
		t.Fatalf("after = %+v", after)
	}
	limited, _ := p.ListEvents(ctx, "tsk_evt", 0, 1)
	if len(limited) != 1 {
		t.Fatalf("limited = %d", len(limited))
	}
}

func TestPostgresAppendEventsConcurrent(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	checkConcurrentAppends(t, p)
}

// TestPostgresEventSequenceMigration: an old database can hold duplicate
// (task_id, seq) rows from the unlocked MAX(seq)+1 race. Opening it removes
// them (keeping the lowest event id) and the unique index then rejects new
// ones (S30-7).
func TestPostgresEventSequenceMigration(t *testing.T) {
	t.Parallel()
	dsn := os.Getenv("ONLYBASH_TEST_DB_URL")
	if dsn == "" {
		t.Skip("ONLYBASH_TEST_DB_URL not set; skipping PostgreSQL tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	schema := "onlybash_test_" + core.NewID("")
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open admin connection: %v", err)
	}
	if err := admin.PingContext(ctx); err != nil {
		admin.Close()
		t.Fatalf("ping admin connection: %v", err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		admin.Close()
	})

	// The pre-PRD-030 events table, with three rows at (tsk_1, 1) and one at
	// (tsk_2, 1).
	if _, err := admin.ExecContext(ctx, `CREATE TABLE `+schema+`.events (
		id      text PRIMARY KEY,
		task_id text NOT NULL DEFAULT '',
		seq     bigint NOT NULL,
		at      timestamptz NOT NULL,
		data    jsonb NOT NULL)`); err != nil {
		t.Fatalf("create old events table: %v", err)
	}
	at := time.Unix(1, 0).UTC()
	for _, row := range [][2]string{
		{"evt_b", "tsk_1"}, {"evt_a", "tsk_1"}, {"evt_c", "tsk_1"}, {"evt_d", "tsk_2"},
	} {
		if _, err := admin.ExecContext(ctx,
			`INSERT INTO `+schema+`.events (id, task_id, seq, at, data) VALUES ($1,$2,1,$3,'{}')`,
			row[0], row[1], at); err != nil {
			t.Fatalf("insert %s: %v", row[0], err)
		}
	}

	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	p, err := OpenPostgres(ctx, dsn+sep+"search_path="+schema)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer p.Close()

	kept := func(task string) []string {
		t.Helper()
		rows, err := p.db.QueryContext(ctx, `SELECT id FROM events WHERE task_id=$1 ORDER BY id`, task)
		if err != nil {
			t.Fatalf("select %s: %v", task, err)
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		return ids
	}
	if got := kept("tsk_1"); len(got) != 1 || got[0] != "evt_a" {
		t.Fatalf("tsk_1 kept %v, want the lowest id evt_a", got)
	}
	if got := kept("tsk_2"); len(got) != 1 || got[0] != "evt_d" {
		t.Fatalf("tsk_2 kept %v", got)
	}

	var indexes int
	if err := p.db.QueryRowContext(ctx,
		`SELECT count(*) FROM pg_indexes WHERE schemaname=$1 AND indexname='events_task_seq_uniq'`, schema).Scan(&indexes); err != nil {
		t.Fatal(err)
	}
	if indexes != 1 {
		t.Fatalf("unique index count = %d, want 1", indexes)
	}
	if _, err := p.db.ExecContext(ctx,
		`INSERT INTO events (id, task_id, seq, at, data) VALUES ('evt_new','tsk_1',1,$1,'{}')`, at); err == nil {
		t.Fatal("duplicate (task_id, seq) accepted after the migration")
	}

	// Idempotent: a second open keeps the de-duplicated rows.
	again, err := OpenPostgres(ctx, dsn+sep+"search_path="+schema)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	again.Close()
	if got := kept("tsk_1"); len(got) != 1 || got[0] != "evt_a" {
		t.Fatalf("after reopen tsk_1 kept %v", got)
	}
}

func TestPostgresArtifacts(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	if err := p.PutArtifact(ctx, &core.Artifact{ID: "art_1", TaskID: "tsk_1", URI: "file:///a", CreatedAt: time.Unix(1, 0).UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := p.PutArtifact(ctx, &core.Artifact{ID: "art_2", TaskID: "tsk_2", URI: "file:///b", CreatedAt: time.Unix(2, 0).UTC()}); err != nil {
		t.Fatal(err)
	}
	got, err := p.GetArtifact(ctx, "art_1")
	if err != nil || got.URI != "file:///a" {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if _, err := p.GetArtifact(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing = %v", err)
	}
	list, _ := p.ListArtifacts(ctx, "tsk_1")
	if len(list) != 1 || list[0].ID != "art_1" {
		t.Fatalf("list = %+v", list)
	}
	all, _ := p.ListArtifacts(ctx, "")
	if len(all) != 2 {
		t.Fatalf("all = %d", len(all))
	}
}

func TestPostgresCheckpoints(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	for _, ts := range []time.Time{time.Unix(1, 0).UTC(), time.Unix(3, 0).UTC(), time.Unix(2, 0).UTC()} {
		if err := p.PutCheckpoint(ctx, &core.Checkpoint{SessionID: "ses_1", TaskID: "tsk_1", CreatedAt: ts}); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := p.LatestCheckpoint(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if !latest.CreatedAt.Equal(time.Unix(3, 0).UTC()) {
		t.Fatalf("latest = %v", latest.CreatedAt)
	}
	if latest.ID == "" {
		t.Fatal("checkpoint id not assigned")
	}
	list, _ := p.ListCheckpoints(ctx, "ses_1", 2)
	if len(list) != 2 || !list[0].CreatedAt.Equal(time.Unix(3, 0).UTC()) {
		t.Fatalf("list = %+v", list)
	}
	if _, err := p.LatestCheckpoint(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing = %v", err)
	}
}

func TestPostgresApprovals(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	a := &core.Approval{ID: "apr_1", TaskID: "tsk_1", State: core.ApprovalPending, RequestedAt: time.Unix(1, 0).UTC()}
	if err := p.CreateApproval(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := p.CreateApproval(ctx, a); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate = %v", err)
	}
	at := time.Unix(5, 0).UTC()
	if err := p.DecideApproval(ctx, "apr_1", core.ApprovalDenied, "alice", at); err != nil {
		t.Fatal(err)
	}
	got, _ := p.GetApproval(ctx, "apr_1")
	if got.State != core.ApprovalDenied || got.DecidedBy != "alice" {
		t.Fatalf("decided = %+v", got)
	}
	if got.DecidedAt == nil || !got.DecidedAt.Equal(at) {
		t.Fatalf("decided at = %v", got.DecidedAt)
	}
	if denied, _ := p.ListApprovals(ctx, "tsk_1", core.ApprovalDenied); len(denied) != 1 {
		t.Fatalf("denied = %d", len(denied))
	}
	if err := p.DecideApproval(ctx, "missing", core.ApprovalDenied, "x", at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing decide = %v", err)
	}
}

func TestPostgresPingClose(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	if err := p.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
}
