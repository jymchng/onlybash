package store

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #110: the plans of the Postgres list queries on a large database.

// pgDataset sizes a generated database.
type pgDataset struct{ sessions, tasks, events int }

// fillPostgres generates a history in creation order, as a daemon writes it:
// one automatic agent per session and 1 in 100 made by hand, tasks spread over
// neighbouring sessions (one session has 2% of them, a quarter are subagents),
// 200 project folders, 20 live sessions, 40 unfinished tasks, and one task
// with a tenth of the events.
func fillPostgres(tb testing.TB, db *sql.DB, n pgDataset) {
	tb.Helper()
	for _, q := range []string{
		`INSERT INTO agents (id, name, created_at, data)
		 SELECT id, name, at, jsonb_build_object('agent_id', id, 'name', name, 'created_at', at,
		        'system_prompt', repeat('You are helpful. ', 20), 'labels',
		        CASE WHEN i % 100 = 0 THEN jsonb_build_object('team', 't' || i % 7)
		             ELSE jsonb_build_object('auto', 'true', 'auto_kind', 'cli', 'created_by', 'ses_' || i) END)
		 FROM (SELECT i, 'agt_' || i AS id, 'agent-' || i AS name,
		              timestamptz '2026-01-01Z' + i * interval '10 min' AS at
		       FROM generate_series(1, {S}) i) g`,
		`INSERT INTO sessions (id, agent_id, machine_id, status, lease_expiry, created_at, data)
		 SELECT id, agent, machine, status, lease, at, jsonb_strip_nulls(jsonb_build_object(
		        'session_id', id, 'agent_id', agent, 'machine_id', machine, 'status', status,
		        'lease_expiry', lease, 'created_at', at, 'workspace', '/home/dev/p' || i % 200,
		        'memory_ref', repeat('m', 500), 'title', CASE WHEN i % 10 = 0 THEN 'name ' || i END, 'archived', CASE WHEN i % 20 = 3 THEN true END, 'spawned_by',
		        CASE WHEN i % 10 = 0 THEN jsonb_build_object('session_id', 'ses_' || i - 1) END))
		 FROM (SELECT i, 'ses_' || i AS id, 'agt_' || i AS agent, 'machine-' || i % 40 AS machine,
		              CASE WHEN i > {S} - 20 THEN 'running' ELSE 'offline' END AS status,
		              CASE WHEN i > {S} - 20 THEN now() + interval '1 day' ELSE timestamptz '2026-01-01Z' + i * interval '11 min' END AS lease,
		              timestamptz '2026-01-01Z' + i * interval '10 min' AS at
		       FROM generate_series(1, {S}) i) g`,
		`INSERT INTO tasks (id, agent_id, session_id, parent_task_id, idempotency_key, state, created_at, data)
		 SELECT id, 'agt_' || s, 'ses_' || s, parent, 'key_' || i, state, at, jsonb_build_object(
		        'task_id', id, 'agent_id', 'agt_' || s, 'session_id', 'ses_' || s, 'parent_task_id', parent,
		        'state', state, 'created_at', at, 'input', repeat('fix the bug ', 20), 'result', repeat('done, all green ', 40),
		        'metadata', jsonb_build_object('project_dir', '/home/dev/p' || s % 200))
		 FROM (SELECT i, 'tsk_' || i AS id,
		              CASE WHEN i % 50 = 0 THEN {S} / 2 ELSE greatest(1, (i::bigint * {S} / {T})::int - i * 7 % 13) END AS s,
		              CASE WHEN i % 4 = 0 THEN 'tsk_' || i - 1 ELSE '' END AS parent,
		              CASE WHEN i > {T} - 40 THEN 'RUNNING' WHEN i % 33 = 0 THEN 'FAILED' ELSE 'COMPLETED' END AS state,
		              timestamptz '2026-01-01Z' + i * interval '10 min' * {S} / {T} AS at
		       FROM generate_series(1, {T}) i) g`,
		// A tenth of the events belong to tsk_1, the others are spread evenly.
		`INSERT INTO events (id, task_id, seq, at, data)
		 SELECT 'evt_' || i, task, seq, at, jsonb_build_object('event_id', 'evt_' || i, 'task_id', task,
		        'seq', seq, 'type', 'model.delta', 'at', at, 'data', jsonb_build_object('text', 'chunk of text'))
		 FROM (SELECT i, CASE WHEN i <= {E} / 10 THEN 'tsk_1' ELSE 'tsk_' || 2 + (i - {E} / 10 - 1) / ({E} / {T}) END AS task,
		              CASE WHEN i <= {E} / 10 THEN i ELSE 1 + (i - {E} / 10 - 1) % ({E} / {T}) END AS seq,
		              timestamptz '2026-01-01Z' + i * interval '1 s' AS at
		       FROM generate_series(1, {E}) i) g`,
		`INSERT INTO approvals (id, task_id, state, requested_at, data)
		 SELECT 'apr_' || i, 'tsk_' || i * 5, state, at, jsonb_build_object('approval_id', 'apr_' || i, 'task_id', 'tsk_' || i * 5,
		        'state', state, 'requested_at', at, 'reason', repeat('run a command ', 10))
		 FROM (SELECT i, CASE WHEN i > {T} / 5 - 10 THEN 'pending' ELSE 'approved' END AS state,
		              timestamptz '2026-01-01Z' + i * interval '1 min' AS at
		       FROM generate_series(1, {T} / 5) i) g`,
		`INSERT INTO artifacts (id, task_id, created_at, data)
		 SELECT 'art_' || i, 'tsk_' || i * 5, timestamptz '2026-01-01Z' + i * interval '1 min',
		        jsonb_build_object('artifact_id', 'art_' || i, 'uri', 'file:///a')
		 FROM generate_series(1, {T} / 5) i`,
		`INSERT INTO checkpoints (id, session_id, task_id, created_at, data)
		 SELECT 'ckpt_' || i, 'ses_' || 1 + i % {S}, 'tsk_' || i, timestamptz '2026-01-01Z' + i * interval '1 min',
		        jsonb_build_object('checkpoint_id', 'ckpt_' || i)
		 FROM generate_series(1, {T}) i`,
		`INSERT INTO workflow_runs (id, session_id, workflow, state, version, created_at, data)
		 SELECT 'wfr_' || i, 'ses_' || i, 'build', state, 1, timestamptz '2026-01-01Z' + i * interval '1 min',
		        jsonb_build_object('run_id', 'wfr_' || i, 'state', state, 'version', 1)
		 FROM (SELECT i, CASE WHEN i > {S} / 4 - 5 THEN 'running' ELSE 'completed' END AS state
		       FROM generate_series(1, {S} / 4) i) g`,
		`VACUUM ANALYZE`,
	} {
		q = strings.NewReplacer("{S}", strconv.Itoa(n.sessions), "{T}", strconv.Itoa(n.tasks), "{E}", strconv.Itoa(n.events)).Replace(q)
		if _, err := db.ExecContext(context.Background(), q); err != nil {
			tb.Fatalf("fill: %v\n%s", err, q)
		}
	}
}

// openPlansPostgres opens a filled database behind a driver that remembers the
// last query, so its plan can be asked for with the same arguments.
func openPlansPostgres(tb testing.TB, n pgDataset) (*Postgres, *countingDriver) {
	tb.Helper()
	dsn, schemaName := testPostgresDSN(tb)
	dsn = dsnInSchema(dsn, schemaName)
	first, err := OpenPostgres(context.Background(), dsn)
	if err != nil {
		tb.Fatal(err)
	}
	first.Close()
	name, d := newCountingDriver()
	db, err := sql.Open(name, dsn)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { db.Close() })
	start := time.Now()
	fillPostgres(tb, db, n)
	tb.Logf("filled %+v in %v", n, time.Since(start).Round(time.Millisecond))
	return &Postgres{db: db}, d
}

// explainLast explains the last query with its own arguments.
func explainLast(tb testing.TB, p *Postgres, d *countingDriver, options string) string {
	tb.Helper()
	got := d.statements()
	return explain(tb, p, statementRun{got[len(got)-1], d.args}, options)
}

func explain(tb testing.TB, p *Postgres, r statementRun, options string) string {
	tb.Helper()
	args := make([]any, len(r.args))
	for i, a := range r.args {
		args[i] = a.Value
	}
	rows, err := p.db.QueryContext(context.Background(), "EXPLAIN "+options+" "+r.q, args...)
	if err != nil {
		tb.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			tb.Fatal(err)
		}
		plan = append(plan, line)
	}
	if err := rows.Err(); err != nil {
		tb.Fatal(err)
	}
	return strings.Join(plan, "\n")
}

// pgListCase is one list as the TUI, the hub, the CLI or the API asks for it.
type pgListCase struct {
	name string
	run  func(context.Context, *Postgres) (int, error)
	// index is the index the plan must use; empty when the list returns the
	// whole table, where a scan is right.
	index string
}

func pgListCases(n pgDataset) []pgListCase {
	tasks := func(f TaskFilter) func(context.Context, *Postgres) (int, error) {
		return func(ctx context.Context, p *Postgres) (int, error) { l, err := p.ListTasks(ctx, f); return len(l), err }
	}
	sessions := func(f SessionFilter) func(context.Context, *Postgres) (int, error) {
		return func(ctx context.Context, p *Postgres) (int, error) {
			l, err := p.ListSessions(ctx, f)
			return len(l), err
		}
	}
	agents := func(f AgentFilter) func(context.Context, *Postgres) (int, error) {
		return func(ctx context.Context, p *Postgres) (int, error) {
			l, err := p.ListAgents(ctx, f)
			return len(l), err
		}
	}
	runs := func(f WorkflowRunFilter) func(context.Context, *Postgres) (int, error) {
		return func(ctx context.Context, p *Postgres) (int, error) {
			l, err := p.ListWorkflowRuns(ctx, f)
			return len(l), err
		}
	}
	events := func(task string, after int64, limit int) func(context.Context, *Postgres) (int, error) {
		return func(ctx context.Context, p *Postgres) (int, error) {
			l, err := p.ListEvents(ctx, task, after, limit)
			return len(l), err
		}
	}
	approvals := func(task, state string) func(context.Context, *Postgres) (int, error) {
		return func(ctx context.Context, p *Postgres) (int, error) {
			l, err := p.ListApprovals(ctx, task, state)
			return len(l), err
		}
	}
	const dir = "/home/dev/p7"
	big := fmt.Sprintf("ses_%d", n.sessions/2)
	mid := &Page{AfterCreatedAt: time.Date(2026, 1, 1, 0, n.sessions/2*10, 0, 0, time.UTC), AfterID: "x"}
	return []pgListCase{
		{"tasks/all", tasks(TaskFilter{}), ""},
		{"tasks/newest_100", tasks(TaskFilter{Descending: true, Limit: 100}), "tasks_created_idx"},
		{"tasks/page_100", tasks(TaskFilter{Descending: true, Page: mid, Limit: 100}), "tasks_created_idx"},
		{"tasks/hub_all", tasks(TaskFilter{Roots: true, LatestPerSession: true}), "tasks_session_latest_idx"},
		{"tasks/hub_all_newest_100", tasks(TaskFilter{Roots: true, LatestPerSession: true, Descending: true, Limit: 100}), "tasks_session_latest_idx"},
		{"tasks/hub_project", tasks(TaskFilter{Roots: true, LatestPerSession: true, ProjectDir: dir}), "tasks_project_dir_idx"},
		{"tasks/project", tasks(TaskFilter{ProjectDir: dir}), "tasks_project_dir_idx"},
		{"tasks/conversations", tasks(TaskFilter{ProjectDir: dir, ExactDir: true, Resumable: true, LatestPerSession: true}), "tasks_project_dir_idx"},
		{"tasks/conversations_newest", tasks(TaskFilter{ProjectDir: dir, ExactDir: true, Resumable: true, Descending: true, Limit: 20}), "Index"},
		{"tasks/session", tasks(TaskFilter{SessionID: "ses_77"}), "tasks_session"},
		{"tasks/session_big", tasks(TaskFilter{SessionID: big}), "tasks_session"},
		{"tasks/session_big_roots", tasks(TaskFilter{SessionID: big, Roots: true}), "tasks_session"},
		{"tasks/session_big_last", tasks(TaskFilter{SessionID: big, Descending: true, Limit: 1}), "tasks_session"},
		{"tasks/agent", tasks(TaskFilter{AgentID: "agt_77", Limit: 1}), "tasks_agent_idx"},
		{"tasks/state_running", tasks(TaskFilter{State: core.TaskRunning}), "tasks_state_idx"},
		{"tasks/state_completed_100", tasks(TaskFilter{State: core.TaskCompleted, Descending: true, Limit: 100}), "tasks_created_idx"},
		{"tasks/subagents", tasks(TaskFilter{ParentTaskID: "tsk_7"}), "tasks_parent_idx"},
		{"sessions/all", sessions(SessionFilter{}), ""},
		{"sessions/newest_100", sessions(SessionFilter{Descending: true, Limit: 100}), "sessions_created_idx"},
		{"sessions/named", sessions(SessionFilter{Named: true}), "sessions_named_idx"},
		{"sessions/archived", sessions(SessionFilter{Archived: true}), "sessions_archived_idx"},
		{"sessions/project", sessions(SessionFilter{ProjectDir: dir}), "sessions_workspace_idx"},
		{"sessions/alive", sessions(SessionFilter{AliveOnly: true}), "sessions_lease_idx"},
		{"sessions/agent", sessions(SessionFilter{AgentID: "agt_77"}), "sessions_agent_idx"},
		{"sessions/spawned_by", sessions(SessionFilter{SpawnedBy: "ses_9"}), "sessions_spawned_by_idx"},
		{"sessions/status_running", sessions(SessionFilter{Status: core.SessionRunning}), "sessions_status_idx"},
		{"sessions/machine", sessions(SessionFilter{MachineID: "machine-3"}), "sessions_machine_idx"},
		{"agents/all", agents(AgentFilter{}), ""},
		{"agents/newest_100", agents(AgentFilter{Descending: true, Limit: 100}), "agents_created_idx"},
		{"agents/hand_made", agents(AgentFilter{ExcludeAuto: true}), "agents_manual_idx"},
		{"agents/name", agents(AgentFilter{Name: "agent-77"}), "agents_name_idx"},
		{"agents/label", agents(AgentFilter{Label: map[string]string{"team": "t3"}}), "agents_labels_idx"},
		{"events/task", events("tsk_77", 0, 0), "events_task_seq"},
		{"events/big_all", events("tsk_1", 0, 0), ""},
		{"events/big_tail", events("tsk_1", int64(n.events/10-20), 0), "events_task_seq"},
		{"events/big_page_100", events("tsk_1", int64(n.events/20), 100), "events_task_seq"},
		{"approvals/task", approvals("tsk_50", ""), "approvals_task_idx"},
		{"approvals/pending", approvals("", core.ApprovalPending), "approvals_task_idx"},
		{"approvals/all", approvals("", ""), ""},
		{"artifacts/task", func(ctx context.Context, p *Postgres) (int, error) {
			l, err := p.ListArtifacts(ctx, "tsk_50")
			return len(l), err
		}, "artifacts_task_idx"},
		{"checkpoints/session", func(ctx context.Context, p *Postgres) (int, error) {
			l, err := p.ListCheckpoints(ctx, "ses_77", 0)
			return len(l), err
		}, "checkpoints_session_idx"},
		{"workflow_runs/active", runs(WorkflowRunFilter{States: []core.WorkflowRunState{core.WorkflowRunning, core.WorkflowPaused, core.WorkflowFailed}}), "workflow_runs_"},
		{"workflow_runs/session", runs(WorkflowRunFilter{SessionID: "ses_77"}), "workflow_runs_session_idx"},
	}
}

var (
	planTime    = regexp.MustCompile(`Execution Time: ([\d.]+) ms`)
	planBuffers = regexp.MustCompile(`Buffers: shared(?: hit=(\d+))?(?: read=(\d+))?`)
)

// BenchmarkPostgresLists fills 20k sessions, 100k tasks and 1M events (about
// 1 GB) in the throwaway database ONLYBASH_TEST_DB_URL names, and measures
// every list. plan-ms and buffers (8 kB pages) come from the plan, which -v
// prints. buffers does not depend on the clock or on the machine's load.
//
//	go test ./internal/store -run '^$' -bench PostgresLists -benchtime 5x -v
func BenchmarkPostgresLists(b *testing.B) {
	n := pgDataset{sessions: 20_000, tasks: 100_000, events: 1_000_000}
	p, d := openPlansPostgres(b, n)
	ctx := context.Background()
	for _, tc := range pgListCases(n) {
		if _, err := tc.run(ctx, p); err != nil {
			b.Fatalf("%s: %v", tc.name, err)
		}
		// The fastest of three: its pages are cached, as in a hub that polls.
		var plan string
		var ms, pages float64
		for i := 0; i < 3; i++ {
			got := explainLast(b, p, d, "(ANALYZE, BUFFERS)")
			m := planTime.FindStringSubmatch(got)
			if m == nil {
				b.Fatalf("%s: no execution time in\n%s", tc.name, got)
			}
			if t, _ := strconv.ParseFloat(m[1], 64); plan == "" || t < ms {
				plan, ms = got, t
			}
			// EXPLAIN is now the driver's last query: ask the list again.
			if _, err := tc.run(ctx, p); err != nil {
				b.Fatalf("%s: %v", tc.name, err)
			}
		}
		b.Logf("%s\n%s", tc.name, plan)
		if m := planBuffers.FindStringSubmatch(plan); m != nil {
			hit, _ := strconv.ParseFloat(m[1], 64)
			read, _ := strconv.ParseFloat(m[2], 64)
			pages = hit + read
		}
		b.Run(tc.name, func(b *testing.B) {
			var rows int
			for i := 0; i < b.N; i++ {
				var err error
				if rows, err = tc.run(ctx, p); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(ms, "plan-ms")
			b.ReportMetric(pages, "buffers")
			b.ReportMetric(float64(rows), "rows")
		})
	}
	// What an existing database pays once, the next time it is opened.
	b.Run("upgrade", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			for _, index := range listIndexes {
				if _, err := p.db.ExecContext(ctx, `DROP INDEX `+index); err != nil {
					b.Fatal(err)
				}
			}
			b.StartTimer()
			if _, err := p.db.ExecContext(ctx, schema); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// TestPostgresListPlansUseIndexes: every list that returns part of a table
// has an index for it. Sequential scans are priced out, so the small dataset
// plans as a large one: a table still scanned has no usable index.
func TestPostgresListPlansUseIndexes(t *testing.T) {
	t.Parallel()
	n := pgDataset{sessions: 1000, tasks: 5000, events: 20_000}
	p, d := openPlansPostgres(t, n)
	ctx := context.Background()
	p.db.SetMaxOpenConns(1) // the setting is per connection
	if _, err := p.db.ExecContext(ctx, `SET enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range pgListCases(n) {
		rows, err := tc.run(ctx, p)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if rows == 0 {
			t.Errorf("%s: no rows, so its plan proves nothing", tc.name)
		}
		plan := explainLast(t, p, d, "(ANALYZE)")
		if !strings.Contains(plan, tc.index) || tc.index != "" && strings.Contains(plan, "Seq Scan") {
			t.Errorf("%s does not use %s:\n%s", tc.name, tc.index, plan)
		}
	}
}

// TestPostgresListIndexesUpgrade: a database made before the card #110
// indexes gets them, and keeps its rows, when it is next opened.
func TestPostgresListIndexesUpgrade(t *testing.T) {
	t.Parallel()
	dsn, schemaName := testPostgresDSN(t)
	dsn = dsnInSchema(dsn, schemaName)
	ctx := context.Background()
	old, err := OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	fillPostgres(t, old.db, pgDataset{sessions: 100, tasks: 500, events: 1000})
	for _, index := range listIndexes {
		if _, err := old.db.ExecContext(ctx, `DROP INDEX `+index); err != nil {
			t.Fatal(err)
		}
	}
	p, err := OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatalf("open the old database: %v", err)
	}
	defer p.Close()
	for _, index := range listIndexes {
		var ok bool
		if err := p.db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, index).Scan(&ok); err != nil || !ok {
			t.Errorf("%s was not created on open (%v)", index, err)
		}
	}
	if l, err := p.ListTasks(ctx, TaskFilter{}); err != nil || len(l) != 500 {
		t.Fatalf("tasks after the upgrade = %d, %v", len(l), err)
	}
}

// listIndexes are the indexes cards #110, #138 and #432 added.
var listIndexes = []string{
	"tasks_created_idx", "tasks_session_latest_idx", "sessions_status_idx", "sessions_machine_idx",
	"agents_created_idx", "agents_manual_idx", "agents_name_idx", "agents_labels_idx",
	"approvals_requested_idx", "workflow_runs_session_idx",
	"sessions_named_idx", "sessions_archived_idx", "checkpoints_task_idx",
}

// TestPostgresListEventsPages: a task with more events than one query reads is
// listed whole, in order, and a limit above the page still holds.
func TestPostgresListEventsPages(t *testing.T) {
	t.Parallel()
	p := openTestPostgres(t)
	ctx := context.Background()
	const n = 2*eventPage + 1
	if _, err := p.db.ExecContext(ctx, `INSERT INTO events (id, task_id, seq, at, data)
		SELECT 'evt_' || i, 'tsk_1', i, now(), jsonb_build_object('seq', i) FROM generate_series(1, $1::int) i`, n); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		after       int64
		limit, want int
	}{
		{0, 0, n}, {1, 0, n - 1}, {n, 0, 0}, {0, eventPage, eventPage}, {0, eventPage + 7, eventPage + 7}, {0, n + 9, n},
	} {
		got, err := p.ListEvents(ctx, "tsk_1", tc.after, tc.limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != tc.want {
			t.Fatalf("after %d limit %d: %d events, want %d", tc.after, tc.limit, len(got), tc.want)
		}
		for i, e := range got {
			if e.Seq != tc.after+int64(i)+1 {
				t.Fatalf("after %d limit %d: event %d has seq %d", tc.after, tc.limit, i, e.Seq)
			}
		}
	}
}

// BenchmarkPostgresWrites measures what the indexes of cards #110 and #138 cost a
// write: the same writes with the indexes as they were before them and as they
// are now, in turns on one large database. wal-B is the log written per
// operation, which does not depend on the clock or on the machine's load.
//
//	go test ./internal/store -run '^$' -bench PostgresWrites -benchtime 2000x
func BenchmarkPostgresWrites(b *testing.B) {
	n := pgDataset{sessions: 20_000, tasks: 100_000, events: 100_000}
	p, _ := openPlansPostgres(b, n)
	ctx := context.Background()
	exec := func(b *testing.B, q string) {
		b.Helper()
		if _, err := p.db.ExecContext(ctx, q); err != nil {
			b.Fatal(err)
		}
	}
	const oldIndex = `CREATE INDEX tasks_session_created_idx ON tasks (session_id, created_at, id)`
	made := 0
	task := func(i int) *core.Task {
		s := i%n.sessions + 1
		return &core.Task{ID: fmt.Sprintf("tsk_w%d", i), AgentID: fmt.Sprintf("agt_%d", s), SessionID: fmt.Sprintf("ses_%d", s),
			State: core.TaskCreated, Input: strings.Repeat("fix the bug ", 20), Result: strings.Repeat("done, all green ", 40),
			Metadata: map[string]string{"project_dir": fmt.Sprintf("/home/dev/p%d", s%200)}, CreatedAt: core.Now()}
	}
	swapped := 0
	for round := 1; round <= 4; round++ {
		for _, indexes := range []string{"before", "now"} {
			exec(b, `DROP INDEX IF EXISTS tasks_session_created_idx, `+strings.Join(listIndexes, ", "))
			if indexes == "before" {
				exec(b, oldIndex)
			} else {
				exec(b, schema)
			}
			for _, op := range []struct {
				name string
				run  func(i int) error
			}{
				{"create_task", func(int) error { made++; return p.CreateTask(ctx, task(made)) }},
				{"change_state", func(int) error {
					swapped++
					t := task(swapped)
					t.State = core.TaskRunning
					return p.CompareAndSwapTask(ctx, t, core.TaskCreated, 0)
				}},
				{"renew_session", func(i int) error {
					return p.HeartbeatSession(ctx, fmt.Sprintf("ses_%d", i*7%n.sessions+1), core.Now(), time.Minute)
				}},
			} {
				b.Run(fmt.Sprintf("%s/%s/%d", op.name, indexes, round), func(b *testing.B) {
					exec(b, `CHECKPOINT`)
					var from, to string
					lsn := func(s *string) {
						if err := p.db.QueryRowContext(ctx, `SELECT pg_current_wal_insert_lsn()`).Scan(s); err != nil {
							b.Fatal(err)
						}
					}
					lsn(&from)
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						if err := op.run(i); err != nil {
							b.Fatal(err)
						}
					}
					b.StopTimer()
					lsn(&to)
					var wal float64
					if err := p.db.QueryRowContext(ctx, `SELECT pg_wal_lsn_diff($1::pg_lsn, $2::pg_lsn)`, to, from).Scan(&wal); err != nil {
						b.Fatal(err)
					}
					b.ReportMetric(wal/float64(b.N), "wal-B")
				})
			}
		}
	}
}
