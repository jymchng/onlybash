package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func newRun(id, session string, state core.WorkflowRunState) *core.WorkflowRun {
	now := time.Now().UTC().Truncate(time.Millisecond)
	return &core.WorkflowRun{ID: id, SessionID: session, Workflow: "goal_flow", State: state, Intent: "x",
		Phase: "clarify", Version: 1, CreatedAt: now, UpdatedAt: now, Context: []byte(`{"version":1}`)}
}

// testWorkflowStore is the WorkflowStore contract (PRD-022) every backend
// passes.
func testWorkflowStore(t *testing.T, st Store) {
	t.Helper()
	ctx := context.Background()
	r := newRun("wfr_a", "ses_1", core.WorkflowRunning)
	if err := st.CreateWorkflowRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateWorkflowRun(ctx, r); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate id: %v", err)
	}
	// One active run per session.
	if err := st.CreateWorkflowRun(ctx, newRun("wfr_b", "ses_1", core.WorkflowPaused)); !errors.Is(err, ErrConflict) {
		t.Fatalf("second active run: %v", err)
	}
	if err := st.CreateWorkflowRun(ctx, newRun("wfr_old", "ses_1", core.WorkflowCompleted)); err != nil {
		t.Fatalf("a finished run beside the active one: %v", err)
	}
	got, err := st.GetWorkflowRun(ctx, "wfr_a")
	var ctxDoc map[string]any
	if err == nil {
		err = json.Unmarshal(got.Context, &ctxDoc)
	}
	if err != nil || got.Intent != "x" || ctxDoc["version"] != float64(1) {
		t.Fatalf("get %+v %v", got, err)
	}
	if _, err := st.GetWorkflowRun(ctx, "wfr_none"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	// CAS.
	got.Version, got.Phase = 2, "decide_goals"
	if err := st.UpdateWorkflowRun(ctx, got, 1); err != nil {
		t.Fatal(err)
	}
	stale := got.Clone()
	stale.Version = 3
	if err := st.UpdateWorkflowRun(ctx, stale, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale CAS: %v", err)
	}
	same := got.Clone()
	if err := st.UpdateWorkflowRun(ctx, same, 2); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("version not grown: %v", err)
	}
	if err := st.UpdateWorkflowRun(ctx, newRun("wfr_none", "ses_9", core.WorkflowRunning), 1); err == nil {
		t.Fatal("update of a missing run")
	}
	act, err := st.ActiveWorkflowRun(ctx, "ses_1")
	if err != nil || act.ID != "wfr_a" || act.Phase != "decide_goals" {
		t.Fatalf("active %+v %v", act, err)
	}
	if _, err := st.ActiveWorkflowRun(ctx, "ses_2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no active: %v", err)
	}
	runs, err := st.ListWorkflowRuns(ctx, WorkflowRunFilter{SessionID: "ses_1"})
	if err != nil || len(runs) != 2 {
		t.Fatalf("list %d %v", len(runs), err)
	}
	runs, _ = st.ListWorkflowRuns(ctx, WorkflowRunFilter{States: []core.WorkflowRunState{core.WorkflowRunning}})
	if len(runs) != 1 || runs[0].ID != "wfr_a" {
		t.Fatalf("by state %v", runs)
	}
	// Finishing frees the session.
	done := act.Clone()
	done.State, done.Version = core.WorkflowCompleted, 3
	if err := st.UpdateWorkflowRun(ctx, done, 2); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateWorkflowRun(ctx, newRun("wfr_c", "ses_1", core.WorkflowRunning)); err != nil {
		t.Fatalf("new run after finishing: %v", err)
	}
	// Purge removes the session's runs.
	now := time.Now().UTC()
	_ = st.CreateSession(ctx, &core.Session{ID: "ses_1", AgentID: "agt_1", Status: core.SessionStopped, CreatedAt: now, UpdatedAt: now, Version: 1, LeaseExpiry: now})
	if _, err := st.PurgeSession(ctx, "ses_1"); err != nil {
		t.Fatal(err)
	}
	if runs, _ := st.ListWorkflowRuns(ctx, WorkflowRunFilter{SessionID: "ses_1"}); len(runs) != 0 {
		t.Fatalf("purge left %d runs", len(runs))
	}
}

func TestMemoryWorkflowStore(t *testing.T) { testWorkflowStore(t, NewMemory()) }

func TestPostgresWorkflowStore(t *testing.T) { testWorkflowStore(t, openTestPostgres(t)) }

// File autosave keeps runs across a restart, unchanged.
func TestMemoryFileKeepsWorkflowRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	m, err := OpenMemoryFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r := newRun("wfr_f", "ses_f", core.WorkflowRunning)
	r.Owner = "daemon-1"
	if err := m.CreateWorkflowRun(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	// An update changes the fingerprint and is saved too.
	r.Version, r.Phase = 2, "implement_goal"
	if err := m.UpdateWorkflowRun(context.Background(), r, 1); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	m2, err := OpenMemoryFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m2.GetWorkflowRun(context.Background(), "wfr_f")
	if err != nil || got.State != core.WorkflowRunning || got.Phase != "implement_goal" || got.Owner != "daemon-1" || got.Version != 2 {
		t.Fatalf("restored %+v %v", got, err)
	}
}
