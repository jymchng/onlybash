package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// openPostgres is a store in a schema of the test's own, in the database
// ONLYBASH_TEST_DB_URL names; without one the test is skipped.
func openPostgres(t testing.TB) *store.Postgres {
	t.Helper()
	return openPostgresAt(t, postgresURL(t))
}

// postgresURL is a new schema.
func postgresURL(t testing.TB) string {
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
	return u.String()
}

func openPostgresAt(t testing.TB, url string) *store.Postgres {
	t.Helper()
	st, err := store.OpenPostgres(context.Background(), url)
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
	if calls, _, err := w.srv.executor.interruptedCalls(ctx, sess, lost.ID); err != nil || len(calls) != 1 {
		t.Fatalf("interrupted calls %+v %v", calls, err)
	}
	if err := w.srv.executor.Run(ctx, lost.ID); err != nil {
		t.Fatal(err)
	}
	if got := waitTask(t, w.srv, lost.ID); got.State != core.TaskCompleted {
		t.Fatalf("%s %q", got.State, got.Error)
	}
}

// resume posts a resume as a client does and returns the HTTP status.
func (w *wakeHarness) resume(id string) int {
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/tasks/"+id+"/resume", nil))
	return rec.Code
}

// Two servers on one database: while one runs a task, for longer than its
// lease lasts unrenewed, no server starts it again.
func TestResumeTaskOfLiveServerPostgres(t *testing.T) {
	st := openPostgres(t)
	var calls atomic.Int32
	entered, release := make(chan struct{}, 4), make(chan struct{})
	provider := func(ctx context.Context, _ model.Request) (*model.Response, error) {
		calls.Add(1)
		entered <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return say("ok")
	}
	a, b := newHarnessWith(t, provider, Options{Store: st}), newHarnessWith(t, provider, Options{Store: st})
	a.srv.Config.LeaseTTL = time.Second
	id := a.mustSubmit("", "deploy", nil)
	<-entered
	for _, wait := range []time.Duration{0, 2500 * time.Millisecond} {
		time.Sleep(wait)
		if code := b.resume(id); code != http.StatusConflict {
			t.Errorf("another server: %d after %s, want 409", code, wait)
		}
		if code := a.resume(id); code != http.StatusConflict {
			t.Errorf("the server that runs it: %d after %s, want 409", code, wait)
		}
	}
	close(release)
	if got := waitTask(t, a.srv, id); got.State != core.TaskCompleted || calls.Load() != 1 {
		t.Fatalf("%s %q after %d model calls", got.State, got.Error, calls.Load())
	}
}

// The task of a server that crashed is refused until that server's lease
// lapses. Then, however many resumes reach both servers at once, one wins.
func TestResumeTaskOfCrashedServerPostgres(t *testing.T) {
	st := openPostgres(t)
	var calls atomic.Int32
	provider := func(context.Context, model.Request) (*model.Response, error) {
		calls.Add(1)
		return say("ok")
	}
	a, b := newHarnessWith(t, provider, Options{Store: st}), newHarnessWith(t, provider, Options{Store: st})
	ctx := context.Background()
	for i := range 10 {
		lost := &core.Task{ID: core.NewID(core.PrefixTask), AgentID: a.agent.ID, SessionID: a.session(nil), Input: "deploy", State: core.TaskRunning,
			Execution: core.DefaultExecutionConfig(), Metadata: map[string]string{}, Version: 1, CreatedAt: core.Now()}
		if err := st.CreateTask(ctx, lost); err != nil {
			t.Fatal(err)
		}
		calls.Store(0) // the session's first turn made one
		if err := st.ClaimTask(ctx, lost.ID, "crashed", 400*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if code := b.resume(lost.ID); code != http.StatusConflict {
			t.Fatalf("resume within the lease: %d, want 409", code)
		}
		time.Sleep(500 * time.Millisecond)
		var won atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})
		for n := range 8 {
			w := []*wakeHarness{a, b}[n%2]
			wg.Go(func() {
				<-start
				switch code := w.resume(lost.ID); code {
				case http.StatusAccepted:
					won.Add(1)
				case http.StatusConflict:
				default:
					t.Errorf("resume: %d", code)
				}
			})
		}
		close(start)
		wg.Wait()
		got := waitTask(t, a.srv, lost.ID)
		if got.State != core.TaskCompleted || won.Load() != 1 || calls.Load() != 1 {
			t.Fatalf("round %d: %s %q, %d resumes accepted, %d model calls", i, got.State, got.Error, won.Load(), calls.Load())
		}
	}
}

// A subagent's task is held by the server that runs it as well.
func TestResumeSubagentTaskOfLiveServerPostgres(t *testing.T) {
	st := openPostgres(t)
	entered, release := make(chan struct{}, 4), make(chan struct{})
	provider := func(ctx context.Context, req model.Request) (*model.Response, error) {
		switch last := lastMessage(req); {
		case strings.Contains(last, "delegate this"):
			return toolCall("c1", "task", map[string]any{"agent_id": "agt_test", "input": "child work"}), nil
		case strings.Contains(last, "child work"):
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return say("ok")
	}
	a, b := newHarnessWith(t, provider, Options{Store: st}), newHarnessWith(t, provider, Options{Store: st})
	id := a.mustSubmit("", "delegate this", map[string]string{"await_background_agents": "true"})
	select {
	case <-entered:
	case <-time.After(20 * time.Second):
		t.Fatal("no subagent started")
	}
	kids, err := st.ListTasks(context.Background(), store.TaskFilter{ParentTaskID: id})
	if err != nil || len(kids) != 1 {
		t.Fatalf("%d subagent tasks, %v", len(kids), err)
	}
	if code := b.resume(kids[0].ID); code != http.StatusConflict {
		t.Errorf("resume: %d, want 409", code)
	}
	close(release)
	got := waitTask(t, a.srv, id)
	a.quiet(got.SessionID)
	if got.State != core.TaskCompleted || len(entered) != 0 {
		t.Fatalf("%s %q, the subagent ran %d more times", got.State, got.Error, len(entered))
	}
}

// unsavedEnds is a database that, while on, fails to save how a task ended,
// which leaves the task to be resumed.
type unsavedEnds struct {
	*store.Postgres
	on atomic.Bool
}

func (u *unsavedEnds) CompareAndSwapTask(ctx context.Context, t *core.Task, state core.TaskState, version int64) error {
	if u.on.Load() && t.State.Terminal() {
		return errors.New("the end is not saved")
	}
	return u.Postgres.CompareAndSwapTask(ctx, t, state, version)
}

// A run that is over holds nothing: with a lease that would last an hour, its
// task resumes at once, wherever and however the run ended.
func TestResumeAtOnceAfterRunEndsPostgres(t *testing.T) {
	const interrupt, stop, finish = "interrupt", "stop the server", "finish"
	for _, c := range []struct {
		name, end   string
		sub, onSame bool
	}{
		{"interrupted, same server", interrupt, false, true},
		{"interrupted, other server", interrupt, false, false},
		{"finished, other server", finish, false, false},
		{"server stopped", stop, false, false},
		{"subagent finished, same server", finish, true, true},
		{"subagent finished, other server", finish, true, false},
		{"subagent, server stopped", stop, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := &unsavedEnds{Postgres: openPostgres(t)}
			entered, release := make(chan struct{}, 8), make(chan struct{})
			provider := func(ctx context.Context, req model.Request) (*model.Response, error) {
				switch last := lastMessage(req); {
				case strings.Contains(last, "delegate this"):
					return toolCall("c1", "task", map[string]any{"agent_id": "agt_test", "input": "the work"}), nil
				case strings.Contains(last, "the work"):
					entered <- struct{}{}
					select {
					case <-release:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				return say("ok")
			}
			a, b := newHarnessWith(t, provider, Options{Store: st}), newHarnessWith(t, provider, Options{Store: st})
			a.srv.Config.LeaseTTL = time.Hour
			input := "the work"
			if c.sub {
				input = "delegate this"
			}
			root := a.mustSubmit("", input, map[string]string{"await_background_agents": "true"})
			select {
			case <-entered:
			case <-time.After(20 * time.Second):
				t.Fatal("no run started")
			}
			id := root
			if c.sub {
				kids, err := st.ListTasks(context.Background(), store.TaskFilter{ParentTaskID: root})
				if err != nil || len(kids) != 1 {
					t.Fatalf("%d subagent tasks, %v", len(kids), err)
				}
				id = kids[0].ID
			}
			if code := b.resume(id); code != http.StatusConflict {
				t.Fatalf("resume while it runs: %d, want 409", code)
			}
			st.on.Store(true)
			switch c.end {
			case interrupt:
				a.srv.executor.Cancel(id)
			case finish:
				close(release)
			case stop:
				if err := a.srv.Close(); err != nil {
					t.Fatal(err)
				}
			}
			eventually(t, "the run is over", func() bool { return !a.srv.executor.Tracked(root) })
			st.on.Store(false)
			if c.end != finish {
				close(release)
			}
			w := b
			if c.onSame {
				w = a
			}
			if code := w.resume(id); code != http.StatusAccepted {
				t.Fatalf("resume after the run: %d, want 202", code)
			}
			if got := waitTask(t, w.srv, id); got.State != core.TaskCompleted {
				t.Fatalf("%s %q", got.State, got.Error)
			}
			eventually(t, "the second run is over", func() bool { return !w.srv.executor.Tracked(id) })
		})
	}
}

// noLeases is a store whose lease claims fail, as when the database is lost
// between creating a task and starting it.
type noLeases struct{ store.Store }

func (noLeases) ClaimTask(context.Context, string, string, time.Duration) error {
	return errors.New("claims fail")
}
func (noLeases) RenewTask(context.Context, string, string, time.Duration) error { return nil }
func (noLeases) ReleaseTask(context.Context, string, string) error              { return nil }

// A task that could not be started says so; it does not stay accepted.
func TestTaskThatCannotStartFails(t *testing.T) {
	w := newHarnessWith(t, okProvider, Options{Store: noLeases{store.NewMemory()}})
	ctx := context.Background()
	id := w.mustSubmit("", "hello", nil)
	if got := waitTask(t, w.srv, id); got.State != core.TaskFailed || !strings.Contains(got.Error, "claims fail") {
		t.Errorf("submitted: %s %q", got.State, got.Error)
	}
	now := core.Now()
	if err := w.srv.Store.CreateSession(ctx, &core.Session{ID: "ses_m", AgentID: w.agent.ID, Status: core.SessionRunning, Version: 1, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	r := &recipient{Recipient: runtime.Recipient{Name: "m", SessionID: "ses_m"}, agentID: w.agent.ID}
	if _, err := w.srv.executor.startMessageTurn(ctx, r, "a message", "ses_x"); err == nil {
		t.Error("the sender was not told")
	}
	ts, err := w.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: "ses_m"})
	if err != nil || len(ts) != 1 || ts[0].State != core.TaskFailed || !strings.Contains(ts[0].Error, "claims fail") {
		t.Errorf("message turn: %+v %v", ts, err)
	}
}

// What a conversation was given is in the database where it is needed and in no
// other table, and after a purge in none.
func TestSecretsInPostgres(t *testing.T) {
	st := openPostgres(t)
	ctx := context.Background()
	w := newHarnessWith(t, okProvider, Options{Store: st})
	mark := func(name string) string { return "mark" + strings.ToLower(core.NewID("")) + name }
	flag, env, said, once := mark("flag"), mark("env"), mark("said"), mark("once")
	project := t.TempDir()
	meta := map[string]string{ProjectDirKey: project, "settings": `{"env":{"A_TOKEN":"` + env + `"}}`,
		"mcp_config": `{"mcpServers":{"x":{"type":"http","url":"http://127.0.0.1:1/","headers":{"X-Key":"` + flag + `"}}}}`}
	body, _ := json.Marshal(map[string]any{"input": "remember " + said, "metadata": meta})
	req := httptest.NewRequest("POST", "/v1/agents/"+w.agent.ID+"/tasks", strings.NewReader(string(body)))
	req.Header.Set("Idempotency-Key", once)
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, req)
	var ref struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ref); err != nil || rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	sid := waitTask(t, w.srv, ref.TaskID).SessionID
	w.quiet(sid)

	db, err := sql.Open("postgres", os.Getenv("ONLYBASH_TEST_DB_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	column := func(query string, args ...any) (out []string) {
		rows, err := db.Query(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	var schema string // of this test, among those of others that run beside it
	for _, s := range column(`SELECT nspname FROM pg_namespace WHERE nspname LIKE 'onlybash_test_%'`) {
		var n int
		if db.QueryRow(`SELECT count(*) FROM "`+s+`".tasks WHERE id = $1`, ref.TaskID).Scan(&n) == nil && n == 1 {
			schema = s
		}
	}
	in := func(value string) (tables []string) {
		for _, name := range column(`SELECT table_name FROM information_schema.tables WHERE table_schema = $1 ORDER BY 1`, schema) {
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM "`+schema+`"."`+name+`" x WHERE strpos(x::text, $1) > 0`, value).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				tables = append(tables, name)
			}
		}
		return tables
	}
	for _, x := range []struct {
		value string
		may   []string
	}{{flag, []string{"tasks"}}, {env, []string{"tasks"}}, {said, []string{"events", "sessions", "tasks"}}, {once, []string{"idempotency", "tasks"}}} {
		got := in(x.value)
		if !slices.Contains(got, "tasks") || slices.ContainsFunc(got, func(n string) bool { return !slices.Contains(x.may, n) }) {
			t.Errorf("%s is in %q", x.value, got)
		}
	}

	plan, err := w.srv.Purge(ctx, project, nil)
	if err != nil || len(plan.Running) > 0 || len(plan.Items) == 0 {
		t.Fatalf("%v %+v", err, plan)
	}
	var ids []string
	for _, x := range plan.Items {
		ids = append(ids, x.ID)
	}
	if _, err := w.srv.Purge(ctx, project, ids); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{flag, env, said} { // a key is kept until it is too old
		if got := in(value); len(got) > 0 {
			t.Errorf("after purge %s is in %q", value, got)
		}
	}
}
