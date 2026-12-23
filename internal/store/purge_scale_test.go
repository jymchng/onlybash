package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #138: deleting a session reads what belongs to it, not the store.

// testPurgeTree: a session goes with its tasks, their subagents' tasks at any
// depth and those subagents' sessions with everything in them; nothing else.
func testPurgeTree(t *testing.T, st Store) {
	ctx := context.Background()
	at := time.Unix(1, 0).UTC()
	for _, id := range []string{"ses_a", "ses_sub", "ses_deep", "ses_other"} {
		if err := st.CreateAgent(ctx, &core.Agent{ID: "agt_" + id, Labels: map[string]string{"auto": "true", "created_by": id}, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateSession(ctx, &core.Session{ID: id, AgentID: "agt_" + id, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	for _, task := range []*core.Task{
		{ID: "tsk_a", SessionID: "ses_a", AgentID: "agt_ses_a"},
		{ID: "tsk_sub", SessionID: "ses_sub", ParentTaskID: "tsk_a", AgentID: "agt_ses_sub"},
		{ID: "tsk_deep", SessionID: "ses_deep", ParentTaskID: "tsk_sub"},
		{ID: "tsk_loose", ParentTaskID: "tsk_deep"},
		{ID: "tsk_beside", SessionID: "ses_deep"},
		{ID: "tsk_other", SessionID: "ses_other", AgentID: "agt_ses_other"},
		{ID: "tsk_nobody"},
	} {
		task.CreatedAt = at
		if err := st.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		if err := st.AppendEvent(ctx, &core.Event{ID: "evt_" + task.ID, TaskID: task.ID, SessionID: task.SessionID, Type: "tool.start", At: at}); err != nil {
			t.Fatal(err)
		}
		if err := st.PutCheckpoint(ctx, &core.Checkpoint{ID: "ckpt_" + task.ID, TaskID: task.ID, SessionID: "ses_other", CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	gone, err := st.PurgeSession(ctx, "ses_a")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(gone)
	assertIDs(t, gone, []string{"ses_a", "ses_deep", "ses_sub"})
	left, err := st.ListTasks(ctx, TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, taskIDs(left), []string{"tsk_nobody", "tsk_other"})
	agents, err := st.ListAgents(ctx, AgentFilter{})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, agentIDs(agents), []string{"agt_ses_other"})
	cps, err := st.ListCheckpoints(ctx, "ses_other", 0)
	if err != nil || len(cps) != 2 {
		t.Fatalf("checkpoints left = %d (%v), want those of the 2 tasks left", len(cps), err)
	}
	for task, want := range map[string]int{"tsk_a": 0, "tsk_sub": 0, "tsk_deep": 0, "tsk_loose": 0, "tsk_beside": 0, "tsk_other": 1, "tsk_nobody": 1} {
		if evs, err := st.ListEvents(ctx, task, 0, 0); err != nil || len(evs) != want {
			t.Errorf("%s has %d events (%v), want %d", task, len(evs), err, want)
		}
	}
}

func TestMemoryPurgeTree(t *testing.T) {
	t.Parallel()
	m := NewMemory()
	testPurgeTree(t, m)
	// The indexes a purge leaves are the ones a rebuild makes.
	index := func() []any {
		for _, sets := range []map[string]map[string]bool{m.tasksBySession, m.tasksByParent, m.sessionsByAgent} {
			for k, set := range sets {
				if len(set) == 0 {
					delete(sets, k)
				}
			}
		}
		return []any{m.eventsByTask, m.tasksBySession, m.tasksByParent, m.taskByKey, m.tasksOfAgent, m.sessionsByAgent}
	}
	got := index()
	m.rebuildIndexesLocked()
	if want := index(); !reflect.DeepEqual(got, want) {
		t.Fatalf("indexes after the purge:\n%v\nrebuilt:\n%v", got, want)
	}
}

func TestPostgresPurgeTree(t *testing.T) {
	t.Parallel()
	testPurgeTree(t, openTestPostgres(t))
}

// TestMemoryPurgeWorkDoesNotGrow counts allocations, not time: deleting a
// session allocates the same in a small and a large store, and keeps the
// encoded records the next save reuses.
func TestMemoryPurgeWorkDoesNotGrow(t *testing.T) {
	ctx := context.Background()
	allocs := func(sessions int) float64 {
		m, err := OpenMemoryFile(filepath.Join(t.TempDir(), "store.json"))
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < sessions; i++ {
			id := fmt.Sprintf("ses_%d", i)
			_ = m.CreateAgent(ctx, &core.Agent{ID: "agt_" + id, Labels: map[string]string{"auto": "true", "created_by": id}})
			_ = m.CreateSession(ctx, &core.Session{ID: id, AgentID: "agt_" + id})
			for j := 0; j < 3; j++ {
				_ = m.CreateTask(ctx, &core.Task{ID: fmt.Sprintf("tsk_%d_%d", i, j), SessionID: id, AgentID: "agt_" + id})
			}
		}
		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		cached, next := len(m.encodeCache), 0
		n := testing.AllocsPerRun(10, func() {
			if _, err := m.PurgeSession(ctx, fmt.Sprintf("ses_%d", next)); err != nil {
				t.Fatal(err)
			}
			next++
		})
		if len(m.encodeCache) < cached-next*5 {
			t.Errorf("%d deletes left %d of %d encoded records", next, len(m.encodeCache), cached)
		}
		return n
	}
	small, large := allocs(50), allocs(2000)
	if large > small*1.5 {
		t.Fatalf("deleting a session allocates %.0f times in a store of 50 sessions and %.0f in one of 2000", small, large)
	}
}

// TestPostgresPurgeUsesIndexes: no statement of a delete scans a table.
func TestPostgresPurgeUsesIndexes(t *testing.T) {
	t.Parallel()
	p, d := openPlansPostgres(t, pgDataset{sessions: 1000, tasks: 5000, events: 20_000})
	ctx := context.Background()
	p.db.SetMaxOpenConns(1) // the setting is per connection
	if _, err := p.db.ExecContext(ctx, `SET enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	d.reset()
	if _, err := p.PurgeSession(ctx, "ses_77"); err != nil {
		t.Fatal(err)
	}
	runs := d.runs
	if len(runs) < 9 {
		t.Fatalf("recorded %d statements", len(runs))
	}
	for _, r := range runs {
		if plan := explain(t, p, r, ""); strings.Contains(plan, "Seq Scan") {
			t.Errorf("%s\n%s", r.q, plan)
		}
	}
}
