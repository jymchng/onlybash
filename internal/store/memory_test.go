package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func testAgent(id string) *core.Agent {
	return &core.Agent{
		ID:           id,
		Name:         "research",
		Model:        "claude-sonnet-5-5",
		Provider:     "anthropic",
		Capabilities: []string{"bash"},
		Labels:       map[string]string{"team": "infra"},
		Sandbox:      core.SandboxConfig{AllowedEnv: []string{"PATH"}},
		CreatedAt:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func testSession(id, agentID string) *core.Session {
	return &core.Session{
		ID:          id,
		AgentID:     agentID,
		MachineID:   "m1",
		Status:      core.SessionRunning,
		LeaseExpiry: time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC),
		CreatedAt:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func testTask(id string) *core.Task {
	return &core.Task{
		ID:        id,
		AgentID:   "agt_1",
		State:     core.TaskCreated,
		Input:     "do the thing",
		Metadata:  map[string]string{"k": "v"},
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestMemoryAgentCRUD(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	a := testAgent("agt_1")
	if err := m.CreateAgent(ctx, a); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := m.CreateAgent(ctx, a); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate create = %v, want ErrConflict", err)
	}

	got, err := m.GetAgent(ctx, "agt_1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "research" {
		t.Fatalf("name = %q", got.Name)
	}

	tests := []struct {
		name    string
		version int64
		wantErr error
	}{
		{"stale version", 7, ErrConflict},
		{"current version", 0, nil},
	}
	for _, tc := range tests {
		t.Run("update/"+tc.name, func(t *testing.T) {
			upd := testAgent("agt_1")
			upd.Description = "updated"
			err := m.UpdateAgent(ctx, upd, tc.version)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("UpdateAgent(version=%d) = %v, want %v", tc.version, err, tc.wantErr)
			}
		})
	}

	got, _ = m.GetAgent(ctx, "agt_1")
	if got.Version != 1 {
		t.Fatalf("version = %d, want 1", got.Version)
	}
	if got.Description != "updated" {
		t.Fatalf("description = %q, want updated", got.Description)
	}

	if err := m.DeleteAgent(ctx, "agt_1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := m.GetAgent(ctx, "agt_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete = %v, want ErrNotFound", err)
	}
	if err := m.DeleteAgent(ctx, "agt_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice = %v, want ErrNotFound", err)
	}
}

func TestMemoryListFilters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	agents := []*core.Agent{
		{ID: "agt_1", Name: "alpha", Labels: map[string]string{"team": "a"}, CreatedAt: time.Unix(1, 0).UTC()},
		{ID: "agt_2", Name: "alpha", Labels: map[string]string{"team": "b"}, CreatedAt: time.Unix(2, 0).UTC()},
		{ID: "agt_3", Name: "beta", Labels: map[string]string{"team": "a"}, CreatedAt: time.Unix(3, 0).UTC()},
	}
	for _, a := range agents {
		if err := m.CreateAgent(ctx, a); err != nil {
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
		{"name and label", AgentFilter{Name: "alpha", Label: map[string]string{"team": "a"}}, []string{"agt_1"}},
		{"limit", AgentFilter{Limit: 2}, []string{"agt_1", "agt_2"}},
		{"no match", AgentFilter{Name: "gamma"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := m.ListAgents(ctx, tc.f)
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

func TestMemoryTaskCAS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()
	if err := m.CreateTask(ctx, testTask("tsk_1")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		mutate   func(*core.Task)
		expected core.TaskState
		version  int64
		wantErr  error
	}{
		{
			name:     "wrong version",
			mutate:   func(t *core.Task) { t.State = core.TaskAccepted },
			expected: core.TaskCreated,
			version:  9,
			wantErr:  ErrConflict,
		},
		{
			name:     "wrong state",
			mutate:   func(t *core.Task) { t.State = core.TaskRunning },
			expected: core.TaskAccepted,
			version:  0,
			wantErr:  ErrConflict,
		},
		{
			name:     "match",
			mutate:   func(t *core.Task) { t.State = core.TaskAccepted },
			expected: core.TaskCreated,
			version:  0,
			wantErr:  nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			task := testTask("tsk_1")
			tc.mutate(task)
			err := m.CompareAndSwapTask(ctx, task, tc.expected, tc.version)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("CAS = %v, want %v", err, tc.wantErr)
			}
		})
	}

	got, _ := m.GetTask(ctx, "tsk_1")
	if got.State != core.TaskAccepted || got.Version != 1 {
		t.Fatalf("after CAS state/version = %s/%d, want ACCEPTED/1", got.State, got.Version)
	}

	if err := m.CompareAndSwapTask(ctx, testTask("tsk_missing"), core.TaskCreated, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("CAS missing = %v, want ErrNotFound", err)
	}
}

func TestMemoryCASConcurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()
	if err := m.CreateTask(ctx, testTask("tsk_1")); err != nil {
		t.Fatal(err)
	}

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			task := testTask("tsk_1")
			task.State = core.TaskAccepted
			err := m.CompareAndSwapTask(ctx, task, core.TaskCreated, 0)
			switch {
			case err == nil:
				mu.Lock()
				wins++
				mu.Unlock()
			case errors.Is(err, ErrConflict):
			default:
				t.Errorf("unexpected err: %v", err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("wins = %d, want exactly 1", wins)
	}
}

func TestMemoryIdempotencyTTL(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	first, err := m.ClaimIdempotency(ctx, "msg_1", 20*time.Millisecond)
	if err != nil || !first {
		t.Fatalf("first claim = %v, %v; want true, nil", first, err)
	}
	second, err := m.ClaimIdempotency(ctx, "msg_1", 20*time.Millisecond)
	if err != nil || second {
		t.Fatalf("second claim = %v, %v; want false, nil", second, err)
	}

	time.Sleep(40 * time.Millisecond)

	third, err := m.ClaimIdempotency(ctx, "msg_1", time.Minute)
	if err != nil || !third {
		t.Fatalf("claim after expiry = %v, %v; want true, nil", third, err)
	}
}

func TestMemoryIdempotencyConcurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	const workers = 32
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := m.ClaimIdempotency(ctx, "same-key", time.Minute)
			if err != nil {
				t.Errorf("claim: %v", err)
				return
			}
			if ok {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("wins = %d, want exactly 1", wins)
	}
}

func TestMemorySessionLeaseExpiry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	now := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	sessions := []*core.Session{
		{ID: "ses_live", AgentID: "agt_1", Status: core.SessionRunning,
			LeaseExpiry: now.Add(time.Minute), CreatedAt: now},
		{ID: "ses_dead", AgentID: "agt_1", Status: core.SessionRunning,
			LeaseExpiry: now.Add(-time.Minute), CreatedAt: now},
		{ID: "ses_offline", AgentID: "agt_1", Status: core.SessionOffline,
			LeaseExpiry: now.Add(-time.Minute), CreatedAt: now},
		{ID: "ses_nolease", AgentID: "agt_1", Status: core.SessionIdle,
			CreatedAt: now},
	}
	for _, s := range sessions {
		if err := m.CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}
	}

	expired, err := m.ExpireSessions(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, expired, []string{"ses_dead"})

	dead, _ := m.GetSession(ctx, "ses_dead")
	if dead.Status != core.SessionOffline {
		t.Fatalf("expired session status = %s, want offline", dead.Status)
	}
	live, _ := m.GetSession(ctx, "ses_live")
	if live.Status != core.SessionRunning {
		t.Fatalf("live session status = %s, want running", live.Status)
	}

	again, err := m.ExpireSessions(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("second sweep expired %v, want none", again)
	}
}

func TestMemoryHeartbeatSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()
	s := testSession("ses_1", "agt_1")
	if err := m.CreateSession(ctx, s); err != nil {
		t.Fatal(err)
	}

	at := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	if err := m.HeartbeatSession(ctx, "ses_1", at, time.Minute); err != nil {
		t.Fatal(err)
	}
	got, _ := m.GetSession(ctx, "ses_1")
	if !got.HeartbeatAt.Equal(at) {
		t.Fatalf("heartbeat = %v, want %v", got.HeartbeatAt, at)
	}
	if !got.LeaseExpiry.Equal(at.Add(time.Minute)) {
		t.Fatalf("lease = %v, want %v", got.LeaseExpiry, at.Add(time.Minute))
	}
	if got.Version != 1 {
		t.Fatalf("version = %d, want 1", got.Version)
	}
	if err := m.HeartbeatSession(ctx, "missing", at, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("heartbeat missing = %v, want ErrNotFound", err)
	}
}

func TestMemorySessionFilters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()
	future := time.Now().UTC().Add(time.Hour)
	past := time.Now().UTC().Add(-time.Hour)
	sessions := []*core.Session{
		{ID: "ses_1", AgentID: "agt_1", MachineID: "m1", Status: core.SessionIdle,
			LeaseExpiry: future, CreatedAt: time.Unix(1, 0).UTC()},
		{ID: "ses_2", AgentID: "agt_1", MachineID: "m2", Status: core.SessionRunning, Archived: true,
			LeaseExpiry: future, CreatedAt: time.Unix(2, 0).UTC()},
		{ID: "ses_3", AgentID: "agt_2", MachineID: "m1", Status: core.SessionIdle,
			LeaseExpiry: past, SpawnedBy: &core.SpawnOrigin{SessionID: "ses_1", TaskID: "tsk_1"}, CreatedAt: time.Unix(3, 0).UTC()},
	}
	for _, s := range sessions {
		if err := m.CreateSession(ctx, s); err != nil {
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
		{"archived", SessionFilter{Archived: true}, []string{"ses_2"}},
		{"limit", SessionFilter{Limit: 1}, []string{"ses_1"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := m.ListSessions(ctx, tc.f)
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

func TestMemoryTaskFilters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()
	tasks := []*core.Task{
		{ID: "tsk_1", AgentID: "agt_1", SessionID: "ses_1", State: core.TaskCreated, CreatedAt: time.Unix(1, 0).UTC()},
		{ID: "tsk_2", AgentID: "agt_1", SessionID: "ses_2", State: core.TaskRunning, CreatedAt: time.Unix(2, 0).UTC()},
		{ID: "tsk_3", AgentID: "agt_2", SessionID: "ses_1", State: core.TaskCreated, CreatedAt: time.Unix(3, 0).UTC()},
	}
	for _, task := range tasks {
		if err := m.CreateTask(ctx, task); err != nil {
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
		{"limit", TaskFilter{Limit: 2}, []string{"tsk_1", "tsk_2"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := m.ListTasks(ctx, tc.f)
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

func TestMemoryDeepCopyIsolation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	in := testAgent("agt_1")
	if err := m.CreateAgent(ctx, in); err != nil {
		t.Fatal(err)
	}
	in.Labels["team"] = "mutated"
	in.Capabilities[0] = "mutated"

	got, _ := m.GetAgent(ctx, "agt_1")
	if got.Labels["team"] != "infra" || got.Capabilities[0] != "bash" {
		t.Fatalf("stored agent mutated through caller: %+v", got)
	}
	got.Labels["team"] = "second-mutation"

	again, _ := m.GetAgent(ctx, "agt_1")
	if again.Labels["team"] != "infra" {
		t.Fatalf("stored agent mutated through read copy: %+v", again)
	}

	task := testTask("tsk_1")
	if err := m.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	task.Metadata["k"] = "mutated"
	stored, _ := m.GetTask(ctx, "tsk_1")
	if stored.Metadata["k"] != "v" {
		t.Fatalf("stored task metadata mutated: %+v", stored.Metadata)
	}
}

func TestMemoryEvents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	for i := 0; i < 3; i++ {
		e := &core.Event{TaskID: "tsk_1", Type: "turn.start", Data: map[string]any{"n": i}}
		if err := m.AppendEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.AppendEvent(ctx, &core.Event{TaskID: "tsk_2", Type: "other"}); err != nil {
		t.Fatal(err)
	}

	got, err := m.ListEvents(ctx, "tsk_1", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("events = %d, want 3", len(got))
	}
	for i, e := range got {
		if e.Seq != int64(i+1) {
			t.Fatalf("event %d seq = %d", i, e.Seq)
		}
		if e.ID == "" {
			t.Fatalf("event %d has no id", i)
		}
	}

	after, _ := m.ListEvents(ctx, "tsk_1", 1, 0)
	if len(after) != 2 || after[0].Seq != 2 {
		t.Fatalf("after seq 1 = %+v", after)
	}
	limited, _ := m.ListEvents(ctx, "tsk_1", 0, 1)
	if len(limited) != 1 {
		t.Fatalf("limited = %d, want 1", len(limited))
	}

	// Mutating the event data after append must not affect stored state.
	got[0].Data["n"] = 99
	fresh, _ := m.ListEvents(ctx, "tsk_1", 0, 1)
	if fresh[0].Data["n"] != 0 {
		t.Fatalf("event data mutated through read copy: %+v", fresh[0].Data)
	}
}

// checkConcurrentAppends is the S30-3 body shared by the Memory and Postgres
// tests: two goroutines append to one task concurrently and every event is
// listed once, in order, with a contiguous sequence.
func checkConcurrentAppends(t *testing.T, st interface {
	EventStore
	EventBatchStore
}) {
	t.Helper()
	ctx := context.Background()
	const (
		workers  = 2
		rounds   = 100
		perBatch = 5
	)
	var wg sync.WaitGroup
	for g := 0; g < workers; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				batch := make([]*core.Event, perBatch)
				for i := range batch {
					batch[i] = &core.Event{TaskID: "tsk_conc", Type: "model.delta", Data: map[string]any{"g": g, "r": r, "i": i}}
				}
				if err := st.AppendEvents(ctx, batch); err != nil {
					t.Errorf("append: %v", err)
					return
				}
				for _, e := range batch {
					if e.Seq == 0 {
						t.Error("AppendEvents did not set the caller's Seq")
					}
				}
			}
		}(g)
	}
	wg.Wait()

	evs, err := st.ListEvents(ctx, "tsk_conc", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := workers * rounds * perBatch; len(evs) != want {
		t.Fatalf("events = %d, want %d", len(evs), want)
	}
	seen := make(map[int64]bool, len(evs))
	for i, e := range evs {
		if seen[e.Seq] {
			t.Fatalf("duplicate sequence %d", e.Seq)
		}
		seen[e.Seq] = true
		if e.Seq != int64(i+1) {
			t.Fatalf("event %d has seq %d, want %d", i, e.Seq, i+1)
		}
	}
}

func TestMemoryAppendEventsConcurrent(t *testing.T) {
	t.Parallel()
	checkConcurrentAppends(t, NewMemory())
}

func TestMemoryAppendEvents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()
	events := []*core.Event{
		{TaskID: "tsk_a", Type: "one"},
		{TaskID: "tsk_b", Type: "one"},
		{TaskID: "tsk_a", Type: "two"},
		{TaskID: "tsk_a", Type: "three"},
	}
	if err := m.AppendEvents(ctx, events); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int64{1, 1, 2, 3} {
		if events[i].Seq != want {
			t.Fatalf("event %d seq = %d, want %d", i, events[i].Seq, want)
		}
	}
	a, _ := m.ListEvents(ctx, "tsk_a", 0, 0)
	if len(a) != 3 || a[0].Type != "one" || a[1].Type != "two" || a[2].Type != "three" {
		t.Fatalf("tsk_a = %+v", a)
	}
}

func TestMemoryArtifacts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	a := &core.Artifact{ID: "art_1", TaskID: "tsk_1", URI: "file:///w/out.txt",
		CreatedAt: time.Unix(1, 0).UTC()}
	if err := m.PutArtifact(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := m.PutArtifact(ctx, &core.Artifact{ID: "art_2", TaskID: "tsk_2",
		URI: "file:///w/other.txt", CreatedAt: time.Unix(2, 0).UTC()}); err != nil {
		t.Fatal(err)
	}

	got, err := m.GetArtifact(ctx, "art_1")
	if err != nil || got.URI != "file:///w/out.txt" {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if _, err := m.GetArtifact(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing = %v, want ErrNotFound", err)
	}

	list, _ := m.ListArtifacts(ctx, "tsk_1")
	if len(list) != 1 || list[0].ID != "art_1" {
		t.Fatalf("list = %+v", list)
	}
	all, _ := m.ListArtifacts(ctx, "")
	if len(all) != 2 {
		t.Fatalf("list all = %d, want 2", len(all))
	}
}

func TestMemoryCheckpoints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	for i, ts := range []time.Time{time.Unix(1, 0).UTC(), time.Unix(3, 0).UTC(), time.Unix(2, 0).UTC()} {
		c := &core.Checkpoint{ID: core.NewID(core.PrefixCheckpoint), SessionID: "ses_1",
			TaskID: "tsk_1", Turn: i, CreatedAt: ts}
		if err := m.PutCheckpoint(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.PutCheckpoint(ctx, &core.Checkpoint{ID: "ckpt_other", SessionID: "ses_2",
		CreatedAt: time.Unix(9, 0).UTC()}); err != nil {
		t.Fatal(err)
	}

	latest, err := m.LatestCheckpoint(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if !latest.CreatedAt.Equal(time.Unix(3, 0).UTC()) {
		t.Fatalf("latest = %v, want t=3", latest.CreatedAt)
	}

	list, _ := m.ListCheckpoints(ctx, "ses_1", 2)
	if len(list) != 2 {
		t.Fatalf("list = %d, want 2", len(list))
	}
	if !list[0].CreatedAt.Equal(time.Unix(3, 0).UTC()) || !list[1].CreatedAt.Equal(time.Unix(2, 0).UTC()) {
		t.Fatalf("list not newest-first: %+v", list)
	}

	if _, err := m.LatestCheckpoint(ctx, "ses_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing latest = %v, want ErrNotFound", err)
	}
}

func TestMemoryApprovals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	a := &core.Approval{ID: "apr_1", TaskID: "tsk_1", Action: "bash",
		Detail: "rm -rf /", State: core.ApprovalPending, RequestedAt: time.Unix(1, 0).UTC()}
	if err := m.CreateApproval(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := m.CreateApproval(ctx, a); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate = %v, want ErrConflict", err)
	}

	pending, _ := m.ListApprovals(ctx, "tsk_1", core.ApprovalPending)
	if len(pending) != 1 {
		t.Fatalf("pending = %d, want 1", len(pending))
	}

	at := time.Unix(5, 0).UTC()
	if err := m.DecideApproval(ctx, "apr_1", core.ApprovalDenied, "alice", at); err != nil {
		t.Fatal(err)
	}
	got, _ := m.GetApproval(ctx, "apr_1")
	if got.State != core.ApprovalDenied || got.DecidedBy != "alice" {
		t.Fatalf("decided = %+v", got)
	}
	if got.DecidedAt == nil || !got.DecidedAt.Equal(at) {
		t.Fatalf("decided at = %v, want %v", got.DecidedAt, at)
	}

	if err := m.DecideApproval(ctx, "apr_1", core.ApprovalExpired, "bob", at); !errors.Is(err, ErrConflict) {
		t.Fatalf("decided twice = %v, want ErrConflict", err)
	}
	if err := m.AnswerApproval(ctx, "apr_1", map[string]string{"q": "yes"}, "bob", at); !errors.Is(err, ErrConflict) {
		t.Fatalf("answered after a decision = %v, want ErrConflict", err)
	}
	if got, _ := m.GetApproval(ctx, "apr_1"); got.State != core.ApprovalDenied || got.DecidedBy != "alice" {
		t.Fatalf("the first decision was overwritten: %+v", got)
	}

	if err := m.DecideApproval(ctx, "missing", core.ApprovalDenied, "x", at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("decide missing = %v, want ErrNotFound", err)
	}
	denied, _ := m.ListApprovals(ctx, "tsk_1", core.ApprovalDenied)
	if len(denied) != 1 {
		t.Fatalf("denied = %d, want 1", len(denied))
	}
	if all, _ := m.ListApprovals(ctx, "", ""); len(all) != 1 {
		t.Fatalf("all = %d, want 1", len(all))
	}
}

func TestMemoryContextCancelled(t *testing.T) {
	t.Parallel()
	m := NewMemory()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := m.GetAgent(ctx, "x"); !errors.Is(err, context.Canceled) {
		t.Fatalf("GetAgent with cancelled ctx = %v, want context.Canceled", err)
	}
	if err := m.Ping(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Ping with cancelled ctx = %v, want context.Canceled", err)
	}
}

func TestMemoryPingClose(t *testing.T) {
	t.Parallel()
	m := NewMemory()
	if err := m.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("close twice: %v", err)
	}
}

func TestMemoryInvalidArguments(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := NewMemory()

	if err := m.CreateAgent(ctx, nil); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("nil agent = %v, want ErrInvalidArgument", err)
	}
	if err := m.CreateAgent(ctx, &core.Agent{}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("empty agent = %v, want ErrInvalidArgument", err)
	}
	if err := m.CreateSession(ctx, nil); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("nil session = %v, want ErrInvalidArgument", err)
	}
	if err := m.CreateTask(ctx, nil); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("nil task = %v, want ErrInvalidArgument", err)
	}
	if err := m.AppendEvent(ctx, nil); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("nil event = %v, want ErrInvalidArgument", err)
	}
}

// testPurgeReapsAgents is S35-3: purging a child session deletes its
// auto-created agent when nothing references it, keeps one another session or
// task still references, and never deletes an unlabeled agent.
func testPurgeReapsAgents(t *testing.T, st Store) {
	t.Helper()
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	auto := func(id, kind, createdBy string) *core.Agent {
		return &core.Agent{ID: id, Labels: map[string]string{"auto": "true", "auto_kind": kind, "created_by": createdBy}, CreatedAt: base}
	}
	for _, a := range []*core.Agent{
		auto("agt_owned", "subagent", "ses_child"),
		auto("agt_shared", "subagent", "ses_child"),
		auto("agt_task_ref", "spawn", "ses_child"),
		{ID: "agt_hand", CreatedAt: base},
	} {
		if err := st.CreateAgent(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []*core.Session{
		{ID: "ses_child", AgentID: "agt_owned", CreatedAt: base},
		{ID: "ses_other", AgentID: "agt_shared", CreatedAt: base},
	} {
		if err := st.CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	for _, task := range []*core.Task{
		{ID: "tsk_child", AgentID: "agt_owned", SessionID: "ses_child", CreatedAt: base},
		{ID: "tsk_other", AgentID: "agt_task_ref", SessionID: "ses_other", CreatedAt: base},
	} {
		if err := st.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := st.PurgeSession(ctx, "ses_child"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetAgent(ctx, "agt_owned"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("owned auto agent after purge = %v, want ErrNotFound", err)
	}
	for _, keep := range []string{"agt_shared", "agt_task_ref", "agt_hand"} {
		if _, err := st.GetAgent(ctx, keep); err != nil {
			t.Fatalf("%s after purge = %v, want kept", keep, err)
		}
	}
}

// TestMemoryPurgeReapsAgents runs S35-3 against the in-memory store.
func TestMemoryPurgeReapsAgents(t *testing.T) {
	t.Parallel()
	testPurgeReapsAgents(t, NewMemory())
}

// testReapAgents is S35-4: the reaper deletes old unreferenced auto agents,
// keeps referenced and unlabeled ones, and honours the retention window and
// the created_by scope.
func testReapAgents(t *testing.T, st Store) {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	old := now.Add(-10 * 24 * time.Hour)
	young := now.Add(-24 * time.Hour)
	mk := func(id string, labels map[string]string, at time.Time) *core.Agent {
		return &core.Agent{ID: id, Labels: labels, CreatedAt: at}
	}
	for _, a := range []*core.Agent{
		mk("agt_old", map[string]string{"auto": "true", "auto_kind": "cli"}, old),
		mk("agt_old_ref", map[string]string{"auto": "true", "auto_kind": "subagent", "created_by": "ses_keep"}, old),
		mk("agt_young", map[string]string{"auto": "true", "auto_kind": "cli"}, young),
		mk("agt_hand", nil, old),
		mk("agt_other_owner", map[string]string{"auto": "true", "auto_kind": "spawn", "created_by": "ses_x"}, old),
	} {
		if err := st.CreateAgent(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CreateSession(ctx, &core.Session{ID: "ses_keep", AgentID: "agt_old_ref", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}

	cutoff, ok := AgentRetentionCutoff(7, now)
	if !ok {
		t.Fatal("7 days must enable the reaper")
	}
	want := []string{"agt_old", "agt_other_owner"}

	// A dry run reports without deleting.
	got, err := st.ReapAgents(ctx, AgentReapOptions{Before: cutoff, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, got, want)
	for _, id := range want {
		if _, err := st.GetAgent(ctx, id); err != nil {
			t.Fatalf("dry run deleted %s: %v", id, err)
		}
	}

	got, err = st.ReapAgents(ctx, AgentReapOptions{Before: cutoff})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, got, want)
	for _, id := range want {
		if _, err := st.GetAgent(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s after reap = %v, want ErrNotFound", id, err)
		}
	}
	for _, keep := range []string{"agt_old_ref", "agt_young", "agt_hand"} {
		if _, err := st.GetAgent(ctx, keep); err != nil {
			t.Fatalf("%s after reap = %v, want kept", keep, err)
		}
	}

	// The created_by scope limits a reap to one owner's agents.
	if err := st.CreateAgent(ctx, mk("agt_old2", map[string]string{"auto": "true", "auto_kind": "cli", "created_by": "ses_y"}, old)); err != nil {
		t.Fatal(err)
	}
	got, err = st.ReapAgents(ctx, AgentReapOptions{CreatedBy: []string{"ses_y"}, Before: cutoff})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, got, []string{"agt_old2"})
	if _, err := st.GetAgent(ctx, "agt_young"); err != nil {
		t.Fatalf("unscoped agent deleted by a scoped reap: %v", err)
	}

	// Zero days deletes as soon as an auto agent is unreferenced.
	cutoff0, ok := AgentRetentionCutoff(0, now)
	if !ok || !cutoff0.Equal(now) {
		t.Fatalf("0 days cutoff = %v, %v", cutoff0, ok)
	}
	got, err = st.ReapAgents(ctx, AgentReapOptions{Before: cutoff0})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, got, []string{"agt_young"})
	if _, err := st.GetAgent(ctx, "agt_old_ref"); err != nil {
		t.Fatalf("referenced agent deleted: %v", err)
	}

	// -1 disables the reaper.
	if _, ok := AgentRetentionCutoff(-1, now); ok {
		t.Fatal("-1 must disable the reaper")
	}
}

// TestMemoryReapAgents runs S35-4 against the in-memory store.
func TestMemoryReapAgents(t *testing.T) {
	t.Parallel()
	testReapAgents(t, NewMemory())
}

func assertIDs(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ids = %v, want %v", got, want)
		}
	}
}
