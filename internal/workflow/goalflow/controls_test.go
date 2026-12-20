package goalflow

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/workflow"
)

func ctl(t *testing.T, f *Flow, op, id, reason string) (map[string]any, bool) {
	t.Helper()
	tt := tool(t, f.tools(f.c.State), op+"_goal")
	data, isErr := call(t, tt, map[string]any{"goal_id": id, "reason": reason})
	if !isErr && tt.EndsTurnIf(data) != (data["control_requested"] == true) {
		t.Fatal("EndsTurnIf disagrees with control_requested")
	}
	return data, isErr
}

// S4: PRD-021's decision table, cell by cell.
func TestControlDecisionTable(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b", "c", "d", "e"}})
	// gol_001 active; others pending.
	if d, isErr := ctl(t, f, "postpone", "gol_002", "later"); isErr || d["disposition"] != "applied" || f.c.Goals.Goals[1].Status != GoalPostponed {
		t.Fatalf("postpone pending: %v", d)
	}
	if d, isErr := ctl(t, f, "postpone", "gol_002", "later"); isErr || d["idempotent"] != true {
		t.Fatalf("postpone postponed: %v", d)
	}
	if d, isErr := ctl(t, f, "skip", "gol_003", "not needed"); isErr || f.c.Goals.Goals[2].Status != GoalSkipped || f.c.Goals.Goals[2].Reason != "not needed" {
		t.Fatalf("skip pending: %v", d)
	}
	if d, isErr := ctl(t, f, "skip", "gol_003", "again"); isErr || d["idempotent"] != true {
		t.Fatalf("skip skipped: %v", d)
	}
	if d, isErr := ctl(t, f, "delete", "gol_004", "dup"); isErr || f.c.Goals.Goals[3].Status != GoalDeleted {
		t.Fatalf("delete pending: %v", d)
	}
	if d, isErr := ctl(t, f, "delete", "gol_003", "x"); isErr || d["idempotent"] != true {
		t.Fatalf("delete skipped (idempotent): %v", d)
	}
	// bring_forward a postponed goal: pending again, before the first pending (gol_005).
	if d, isErr := ctl(t, f, "bring_forward", "gol_002", "now"); isErr || f.c.Goals.Goals[f.c.Goals.Index("gol_002")].Status != GoalPending {
		t.Fatalf("bring forward postponed: %v", d)
	}
	if f.c.Goals.Index("gol_002") > f.c.Goals.Index("gol_005") {
		t.Fatal("not before the first pending goal")
	}
	if d, isErr := ctl(t, f, "bring_forward", "gol_002", "now"); isErr || d["idempotent"] != true {
		t.Fatalf("bring forward first pending: %v", d)
	}
	refusals := []struct{ op, id, reason, code string }{
		{"bring_forward", "gol_001", "x", "active_bring_forward"},
		{"skip", "gol_nope", "x", "goal_id_unknown"},
		{"skip", "", "x", "goal_id_invalid"},
		{"skip", "gol_005", " ", "reason_empty"},
		{"skip", "gol_005", strings.Repeat("r", DefaultLimits.MaxReason+1), "reason_too_long"},
		{"postpone", "gol_004", "x", "terminal"},
		{"bring_forward", "gol_003", "x", "terminal"},
	}
	for _, r := range refusals {
		if d, isErr := ctl(t, f, r.op, r.id, r.reason); !isErr || d["error_code"] != r.code || d["fix"] == "" {
			t.Errorf("%s %s: %v", r.op, r.id, d)
		}
	}
	rev := f.c.Goals.Revision
	// Active goal: a request, the turn ends, the transition tool waits.
	d, isErr := ctl(t, f, "skip", "gol_001", "blocked upstream")
	if isErr || d["control_requested"] != true || f.c.Goals.Goals[0].Status != GoalActive || f.c.Goals.Goals[0].ControlRequest == nil {
		t.Fatalf("skip active: %v", d)
	}
	if f.c.Goals.Revision != rev+1 {
		t.Fatal("the request was not saved through the atomic path")
	}
	if d, isErr := ctl(t, f, "skip", "gol_001", "again"); isErr || d["idempotent"] != true {
		t.Fatalf("same op again: %v", d)
	}
	if d, isErr := ctl(t, f, "delete", "gol_001", "x"); !isErr || d["error_code"] != "already_requested" {
		t.Fatalf("other op: %v", d)
	}
	if d, isErr := call(t, tool(t, f.tools(ImplementGoal), "goal_implemented"), map[string]any{"summary": "s", "files": []string{}}); !isErr || d["error_code"] != "control_requested" {
		t.Fatalf("transition during a request: %v", d)
	}
	// Finalised once at the safe boundary.
	v, err := f.After(completed("t"))
	if err != nil || v != (workflow.Verdict{}) {
		t.Fatal(v, err)
	}
	g := f.c.Goals.Goals[0]
	if g.Status != GoalSkipped || g.ControlRequest != nil || f.c.Goals.ActiveID != "gol_002" || f.Phase() != "implement_goal" {
		t.Fatalf("finalised: %+v active %s phase %s", g, f.c.Goals.ActiveID, f.Phase())
	}
	revs := len(f.c.Goals.Receipts)
	if v, _ := f.After(completed("t")); v != (workflow.Verdict{}) || len(f.c.Goals.Receipts) != revs+0 && f.c.Attempts.Idle != 1 {
		t.Fatal("finalised twice")
	}
	for i := 1; i < len(f.c.Goals.Receipts); i++ {
		if f.c.Goals.Receipts[i].Revision <= f.c.Goals.Receipts[i-1].Revision {
			t.Fatal("receipt revisions not increasing")
		}
	}
	// Only one unresolved goal left: postponing it is refused.
	only := newFlow(t, workflow.StartOptions{Goals: []string{"a"}})
	if d, isErr := ctl(t, only, "postpone", "gol_001", "x"); !isErr || d["error_code"] != "no_alternative" {
		t.Fatalf("only unresolved: %v", d)
	}
	// Postponed goals are promoted only when no pending goal remains.
	p := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b", "c"}})
	ctl(t, p, "postpone", "gol_002", "later")
	ctl(t, p, "skip", "gol_001", "x")
	_, _ = p.After(completed("t"))
	if p.c.Goals.ActiveID != "gol_003" {
		t.Fatalf("pending first: active %s", p.c.Goals.ActiveID)
	}
	ctl(t, p, "skip", "gol_003", "x")
	_, _ = p.After(completed("t"))
	if p.c.Goals.ActiveID != "gol_002" || p.Phase() != "implement_goal" {
		t.Fatalf("postponed promoted last: active %s", p.c.Goals.ActiveID)
	}
	ctl(t, p, "skip", "gol_002", "x")
	_, _ = p.After(completed("t"))
	if p.Phase() != "summarize" || p.c.Goals.ActiveID != "" {
		t.Fatalf("nothing left: %s", p.Phase())
	}
}

// A verdict and a control in the same round: the transition wins.
func TestTransitionWinsOverControl(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b"}})
	tools := f.tools(ImplementGoal)
	call(t, tool(t, tools, "goal_implemented"), map[string]any{"summary": "s", "files": []string{}})
	if d, isErr := call(t, tool(t, tools, "skip_goal"), map[string]any{"goal_id": "gol_001", "reason": "x"}); !isErr || d["error_code"] != "transition_already_recorded" {
		t.Fatalf("%v", d)
	}
}

// Person controls run the same table; an active request reports Requested.
func TestPersonControl(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b"}})
	stale := int64(0)
	if _, err := f.Control(OpSkip, "gol_002", "x", &stale); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("stale: %v", err)
	}
	res, err := f.Control(OpSkip, "gol_001", "the person says so", nil)
	if err != nil || !res.Requested || f.c.Goals.Goals[0].ControlRequest.Source != "person" {
		t.Fatalf("%+v %v", res, err)
	}
	// The cancelled phase task finalises instead of pausing.
	v, _ := f.After(workflow.PhaseOutcome{State: "CANCELLED"})
	if v.Pause != "" || f.c.Goals.Goals[0].Status != GoalSkipped {
		t.Fatalf("cancelled with a request: %+v", v)
	}
}

// A transition whose save fails is rolled back entirely: data and phase.
func TestTransitionSaveFailureRollsBack(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b"}})
	f.c.State = VerifyGoal
	before := f.Context()
	f.SetPersist(func(json.RawMessage) error { return errors.New("store down") })
	d, isErr := call(t, tool(t, f.tools(VerifyGoal), "verify_goal"), map[string]any{"satisfied": true, "evidence": "ok"})
	if !isErr || d["error_code"] != "goal_store_unavailable" {
		t.Fatalf("%v", d)
	}
	after := f.Context()
	if after.State != VerifyGoal || after.Goals.Goals[0].Status != GoalActive || after.Goals.Revision != before.Goals.Revision || f.recorded != nil {
		t.Fatalf("not rolled back: %+v", after)
	}
	// The tool can be called again once the store is back.
	f.SetPersist(func(json.RawMessage) error { return nil })
	if d, isErr := call(t, tool(t, f.tools(VerifyGoal), "verify_goal"), map[string]any{"satisfied": true, "evidence": "ok"}); isErr {
		t.Fatalf("retry: %v", d)
	}
}

// The codec refuses a control request outside a goal phase (022 §5).
func TestRestoreRefusesMisplacedRequest(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b"}})
	ctl(t, f, "skip", "gol_001", "x")
	f.c.State = Summarize
	raw, _ := f.Snapshot()
	if _, err := Restore(raw, DefaultLimits); err == nil {
		t.Fatal("accepted a request in summarize")
	}
}

// Every tool schema is a valid JSON Schema object: "required" is an array,
// never null (the live run's gateway refused list_goals for it).
func TestToolSchemasRequiredIsArray(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a"}})
	for _, s := range []State{Clarify, DecideGoals, ImplementGoal, VerifyGoal, Summarize} {
		for _, tt := range f.tools(s) {
			raw, _ := json.Marshal(tt.Schema.Parameters)
			if strings.Contains(string(raw), `"required":null`) {
				t.Errorf("%s: %s", tt.Schema.Name, raw)
			}
		}
	}
}
