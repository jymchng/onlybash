package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// testSpending: replies add up per day, project and model, and stay when
// their conversation is deleted.
func testSpending(t *testing.T, st Store) {
	ctx := context.Background()
	if got, err := st.ListSpending(ctx, ""); err != nil || len(got) != 0 {
		t.Fatalf("an empty store: %v %v", got, err)
	}
	if err := st.CreateSession(ctx, &core.Session{ID: "ses_a", CreatedAt: time.Unix(1, 0)}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []core.Spending{
		{Day: "2026-12-22", Project: "/a", Model: "m", Session: "ses_b", InputTokens: 1, CostUSD: 0.5},
		{Day: "2026-12-23", Project: "/a", Model: "m", Session: "ses_a", InputTokens: 10, OutputTokens: 5, CacheReadTokens: 3, CacheWriteTokens: 2, CostUSD: 1.5},
		{Day: "2026-12-23", Project: "/a", Model: "m", Session: "ses_b", InputTokens: 10, UnpricedTokens: 10},
		{Day: "2026-12-23", Project: "/b", Model: "m", OutputTokens: 1, CostUSD: 0.25}, // of no conversation
	} {
		if err := st.AddSpending(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.AddSpending(ctx, core.Spending{Model: "m"}); err == nil {
		t.Error("spending without a day was accepted")
	}
	if _, err := st.PurgeSession(ctx, "ses_a"); err != nil {
		t.Fatal(err)
	}
	want := []core.Spending{
		{Day: "2026-12-23", Project: "/a", Model: "m", InputTokens: 20, OutputTokens: 5, CacheReadTokens: 3, CacheWriteTokens: 2, CostUSD: 1.5, UnpricedTokens: 10},
		{Day: "2026-12-23", Project: "/b", Model: "m", OutputTokens: 1, CostUSD: 0.25},
	}
	if got, err := st.ListSpending(ctx, "2026-12-23"); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v %v", got, err)
	}
	if got, err := st.ListSpending(ctx, ""); err != nil || len(got) != 3 {
		t.Errorf("all days: %+v %v", got, err)
	}
	testConversationSpending(t, st)
	testProviderSpending(t, st)
}

// The same model at two providers is two rows; what has no provider is a third.
func testProviderSpending(t *testing.T, st Store) {
	t.Helper()
	ctx := context.Background()
	day := "2027-01-01"
	for _, s := range []core.Spending{
		{Day: day, Project: "/p", Model: "m", Provider: "work", InputTokens: 10, CostUSD: 0.1},
		{Day: day, Project: "/p", Model: "m", Provider: "home", InputTokens: 20, CostUSD: 0.5},
		{Day: day, Project: "/p", Model: "m", Provider: "home", OutputTokens: 4, UnpricedTokens: 4},
		{Day: day, Project: "/p", Model: "m", InputTokens: 7, UnpricedTokens: 7},
		{Day: day, Project: "/p", Model: "n", Provider: "home", CacheReadTokens: 3, CostUSD: 0.7},
	} {
		if err := st.AddSpending(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	want := []core.Spending{
		{Day: day, Project: "/p", Model: "m", InputTokens: 7, UnpricedTokens: 7},
		{Day: day, Project: "/p", Model: "m", Provider: "home", InputTokens: 20, OutputTokens: 4, CostUSD: 0.5, UnpricedTokens: 4},
		{Day: day, Project: "/p", Model: "m", Provider: "work", InputTokens: 10, CostUSD: 0.1},
		{Day: day, Project: "/p", Model: "n", Provider: "home", CacheReadTokens: 3, CostUSD: 0.7},
	}
	got, err := st.ListSpending(ctx, day)
	for i := range got { // PostgreSQL takes a difference for the first
		if got[i].CostUSD < 1e-9 {
			got[i].CostUSD = 0
		}
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("by provider: %+v %v", got, err)
	}
}

func testConversationSpending(t *testing.T, st Store) {
	t.Helper()
	ctx := context.Background()
	a := core.Spending{Session: "ses_a", Project: "/a", InputTokens: 10, OutputTokens: 5, CacheReadTokens: 3, CacheWriteTokens: 2, CostUSD: 1.5}
	b := core.Spending{Session: "ses_b", Project: "/a", InputTokens: 11, CostUSD: 0.5, UnpricedTokens: 10}
	today := b
	today.InputTokens, today.CostUSD = 10, 0
	for _, c := range []struct {
		since, project string
		limit          int
		want           []core.Spending
	}{
		{"", "", 10, []core.Spending{a, b}},
		{"", "", 1, []core.Spending{a}},
		{"2026-12-23", "/a", 10, []core.Spending{a, today}},
		{"", "/b", 10, []core.Spending{}},
	} {
		if got, err := st.ListConversationSpending(ctx, c.since, c.project, c.limit); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("since %q in %q: %+v %v, want %+v", c.since, c.project, got, err, c.want)
		}
	}
	for session, want := range map[string]core.Spending{"ses_b": b, "ses_none": {}, "": {}} {
		want.Session, want.Project = "", ""
		if got, err := st.ConversationSpending(ctx, session); err != nil || got != want {
			t.Errorf("of %q: %+v %v, want %+v", session, got, err, want)
		}
	}
}

func TestMemorySpending(t *testing.T) {
	t.Parallel()
	testSpending(t, NewMemory())
	path := filepath.Join(t.TempDir(), "state.json")
	m, err := OpenMemoryFile(path)
	if err != nil {
		t.Fatal(err)
	}
	testSpending(t, m)
	want, _ := m.ListSpending(context.Background(), "")
	// A crash: nothing was saved, and the last line was cut short.
	file := filepath.Join(filepath.Dir(path), SpendingFile)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(data, `{"day":"2026-12-2`...), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if m, err = OpenMemoryFile(path); err != nil {
			t.Fatal(err)
		}
		if got, err := m.ListSpending(context.Background(), ""); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("read back %+v %v, want %+v", got, err, want)
		}
		testConversationSpending(t, m)
	}
	// A file that cannot be read is an error, not an empty report.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0o700); err != nil {
		t.Fatal(err)
	}
	if m, err = OpenMemoryFile(path); err == nil || m == nil {
		t.Fatalf("%v %v", m, err)
	}
	if _, err := m.ListSpending(context.Background(), ""); err == nil {
		t.Error("no error")
	}
}

func TestAppendLine(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "f")
	for _, l := range []string{"one", "two"} {
		if err := appendLine(path, []byte(l)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Truncate(path, 6); err != nil { // "one\ntw"
		t.Fatal(err)
	}
	if err := appendLine(path, []byte("three")); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "one\ntw\nthree\n" {
		t.Errorf("%q %v", b, err)
	}
}

func TestPostgresSpending(t *testing.T) {
	t.Parallel()
	testSpending(t, openTestPostgres(t))
}

// earlierRuns fills st with n finished runs from before spending was kept: 100
// a day, 10 projects, 2 models, every tenth without a price.
func earlierRuns(t *testing.T, st Store, n int) {
	t.Helper()
	ctx := context.Background()
	for i := range 2 {
		if err := st.CreateAgent(ctx, &core.Agent{ID: fmt.Sprintf("agt_%d", i), Model: fmt.Sprintf("m%d", i), CreatedAt: time.Unix(1, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	events := make([]*core.Event, 0, 500)
	for i := range n {
		id, at := fmt.Sprintf("tsk_%d", i), time.Date(2026, 1, 1+i/100, 12, 0, 0, 0, time.Local)
		task := &core.Task{ID: id, AgentID: fmt.Sprintf("agt_%d", i%2), State: core.TaskCompleted, CreatedAt: at,
			Metadata: map[string]string{"project_dir": fmt.Sprintf("/p%d", i/2%10)}}
		if i%20 == 4 {
			task.Metadata = map[string]string{"project_dir": "/worktree", "settings_dir": "/p2"}
		}
		if err := st.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		cost := 0.5
		if i%10 == 0 {
			cost = 0
		}
		events = append(events, &core.Event{ID: "evt_" + id, TaskID: id, Type: "task.completed", At: at,
			Data: map[string]any{"input_tokens": 100, "output_tokens": 10, "cost_usd": cost}})
		if len(events) == cap(events) || i == n-1 {
			if err := st.(EventBatchStore).AppendEvents(ctx, events); err != nil {
				t.Fatal(err)
			}
			events = events[:0]
		}
	}
}

// unsavedRuns adds a --no-session-persistence run that is still stored, and
// its subagent: neither is counted.
func unsavedRuns(t *testing.T, st Store) {
	t.Helper()
	ctx := context.Background()
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	for _, task := range []*core.Task{
		{ID: "tsk_unsaved", Metadata: map[string]string{"project_dir": "/p0", "no_session_persistence": "true"}},
		{ID: "tsk_unsaved_sub", ParentTaskID: "tsk_unsaved", Metadata: map[string]string{"project_dir": "/p0"}},
	} {
		task.AgentID, task.State, task.CreatedAt = "agt_0", core.TaskCompleted, at
		if err := st.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		if err := st.(EventBatchStore).AppendEvents(ctx, []*core.Event{{ID: "evt_" + task.ID, TaskID: task.ID, Type: "task.completed", At: at,
			Data: map[string]any{"input_tokens": 100, "output_tokens": 10, "cost_usd": 0.5}}}); err != nil {
			t.Fatal(err)
		}
	}
}

// checkEarlier: the runs were counted once, and the report's size and time
// depend on days, projects and models only.
func checkEarlier(t *testing.T, st Store, n int) {
	t.Helper()
	var rows []core.Spending
	var err error
	const reads = 50
	start := time.Now()
	for range reads {
		rows, err = st.ListSpending(context.Background(), "")
	}
	t.Logf("%d runs, %d rows, read in %v", n, len(rows), time.Since(start)/reads)
	if err != nil || len(rows) != n/5 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	var sum core.Spending
	for _, r := range rows {
		if r.Project == "/worktree" || r.Model == "" {
			t.Fatalf("row %+v", r)
		}
		sum.Add(r)
	}
	if want := (core.Spending{InputTokens: int64(n) * 100, OutputTokens: int64(n) * 10, CostUSD: 0.45 * float64(n), UnpricedTokens: int64(n) * 11}); sum != want {
		t.Errorf("sum %+v, want %+v", sum, want)
	}
}

// Card #166: 10,000 runs from before the upgrade are added up once.
func TestMemoryEarlierSpending(t *testing.T) {
	const n = 10_000
	dir := t.TempDir()
	state, sessions := filepath.Join(dir, "daemon", "state.json"), filepath.Join(dir, "sessions")
	m, err := OpenMemoryFileWithSessionLogs(state, sessions, 0)
	if err != nil {
		t.Fatal(err)
	}
	earlierRuns(t, m, n)
	unsavedRuns(t, m)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(state), SpendingFile)); err != nil {
		t.Fatal(err)
	}
	for _, what := range []string{"first open", "second open"} {
		start := time.Now()
		if m, err = OpenMemoryFileWithSessionLogs(state, sessions, 0); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %v", what, time.Since(start))
		start = time.Now()
		m.earlierSpending()
		t.Logf("adding up the runs: %v", time.Since(start))
		checkEarlier(t, m, n)
	}
}

func TestPostgresEarlierSpending(t *testing.T) {
	t.Parallel()
	const n = 10_000
	p := openTestPostgres(t)
	ctx := context.Background()
	earlierRuns(t, p, 100) // as the store writes them; the other days are copies
	for _, q := range []string{
		`INSERT INTO tasks (id, agent_id, state, created_at, data)
		 SELECT id || '_' || d, agent_id, state, created_at + d * interval '1 day', data FROM tasks, generate_series(1, 99) d`,
		`INSERT INTO events (id, task_id, seq, at, data)
		 SELECT id || '_' || d, task_id || '_' || d, seq, at + d * interval '1 day', data FROM events, generate_series(1, 99) d`,
		`DROP TABLE spending`,
	} {
		if _, err := p.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	unsavedRuns(t, p)
	for range 2 {
		start := time.Now()
		if err := p.migrateSpending(ctx); err != nil {
			t.Fatal(err)
		}
		t.Logf("migration: %v", time.Since(start))
		checkEarlier(t, p, n)
	}
}
