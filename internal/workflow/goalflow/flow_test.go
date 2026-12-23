package goalflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/workflow"
)

func newFlow(t *testing.T, opts workflow.StartOptions) *Flow {
	t.Helper()
	n := 0
	f, err := newFlowWith("build a rate limiter", opts, DefaultLimits, func() string { n++; return fmt.Sprintf("gol_%03d", n) })
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func tool(t *testing.T, tools []runtime.TurnTool, name string) runtime.TurnTool {
	t.Helper()
	for _, tt := range tools {
		if tt.Schema.Name == name {
			return tt
		}
	}
	t.Fatalf("tool %s not offered", name)
	return runtime.TurnTool{}
}

func call(t *testing.T, tt runtime.TurnTool, args any) (map[string]any, bool) {
	t.Helper()
	raw, _ := json.Marshal(args)
	return tt.Call(context.Background(), raw)
}

func spec(t *testing.T, f *Flow) workflow.PhaseSpec {
	t.Helper()
	s, err := f.Spec()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func completed(id string) workflow.PhaseOutcome {
	return workflow.PhaseOutcome{TaskID: id, State: core.TaskCompleted}
}

func TestStateTransitionTable(t *testing.T) {
	all := []State{Clarify, DecideGoals, ImplementGoal, VerifyGoal, Summarize, Complete, Failed}
	legal := map[[2]State]bool{}
	for from, tos := range edges {
		for _, to := range tos {
			legal[[2]State{from, to}] = true
		}
	}
	// The PRD-019 table, spelled out.
	for _, e := range [][2]State{
		{Clarify, DecideGoals}, {DecideGoals, ImplementGoal}, {ImplementGoal, VerifyGoal},
		{VerifyGoal, ImplementGoal}, {VerifyGoal, Summarize}, {ImplementGoal, Summarize},
		{Summarize, Complete}, {Clarify, Failed}, {ImplementGoal, ImplementGoal},
	} {
		if !legal[e] {
			t.Errorf("edge %s -> %s missing", e[0], e[1])
		}
	}
	for _, from := range all {
		for _, to := range all {
			_, err := from.TransitionTo(to)
			if legal[[2]State{from, to}] != (err == nil) {
				t.Errorf("%s -> %s: err %v", from, to, err)
			}
		}
	}
	for _, bad := range [][2]State{{Clarify, ImplementGoal}, {DecideGoals, Summarize}, {Complete, Clarify}, {Summarize, ImplementGoal}} {
		if _, err := bad[0].TransitionTo(bad[1]); !errors.Is(err, ErrIllegalEdge) {
			t.Errorf("%s -> %s allowed", bad[0], bad[1])
		}
	}
}

func TestPhaseSpecs(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{})
	s := spec(t, f)
	if s.Phase != "clarify" || s.ModeCeiling != core.PermPlan {
		t.Fatalf("clarify spec %+v", s)
	}
	if !strings.HasPrefix(s.SystemPrompt, Contract) || !strings.Contains(s.SystemPrompt, "[goal-flow phase: clarify]") {
		t.Fatal("system prompt: contract first, then the marker")
	}
	if len(s.Tools) != 1 || s.Tools[0].Schema.Name != "complete_clarification" || !s.Tools[0].EndsTurn || !s.Tools[0].Pinned {
		t.Fatalf("clarify tools %+v", s.Tools)
	}
	// The contract is identical across phases (prompt caching).
	g := newFlow(t, workflow.StartOptions{Goals: []string{"a"}})
	if gs := spec(t, g); gs.ModeCeiling != "" || !strings.HasPrefix(gs.SystemPrompt, Contract) {
		t.Fatalf("implement spec %+v", gs)
	}
}

func TestClarifyRejectsAndRecordsOnce(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{})
	cc := tool(t, spec(t, f).Tools, "complete_clarification")
	if d, isErr := call(t, cc, map[string]any{"notes": "  "}); !isErr || d["error_code"] != "notes_empty" || d["fix"] == "" {
		t.Fatalf("empty notes: %v", d)
	}
	if d, isErr := call(t, cc, map[string]any{"notes": "x", "extra": 1}); !isErr || d["error_code"] != "arguments_invalid" {
		t.Fatalf("unknown field: %v", d)
	}
	if d, isErr := call(t, cc, map[string]any{"notes": "no questions were needed"}); isErr || d["ok"] != true {
		t.Fatalf("valid: %v", d)
	}
	if d, isErr := call(t, cc, map[string]any{"notes": "again"}); !isErr || d["error_code"] != "transition_already_recorded" {
		t.Fatalf("second: %v", d)
	}
	if f.Phase() != "decide_goals" {
		t.Fatalf("the tool did not move the phase: %s", f.Phase())
	}
	v, err := f.After(completed("t1"))
	if err != nil || v != (workflow.Verdict{}) || f.Phase() != "decide_goals" {
		t.Fatalf("after: %v %v %s", v, err, f.Phase())
	}
	// A stale tool from the clarify task cannot move decide_goals.
	cc2 := tool(t, (&Flow{c: Context{State: Clarify}, lim: DefaultLimits}).tools(Clarify), "complete_clarification")
	_ = cc2
	stale := f.tools(Clarify)[0]
	if d, isErr := call(t, stale, map[string]any{"notes": "x"}); !isErr || d["error_code"] != "phase_changed" {
		t.Fatalf("stale tool: %v", d)
	}
}

func TestFinalizeGoalsValidation(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{SkipClarify: true})
	fg := tool(t, spec(t, f).Tools, "finalize_goals")
	cases := []struct {
		args any
		code string
	}{
		{map[string]any{"goals": "one"}, "goals_not_array"},
		{map[string]any{"goals": []any{}}, "goals_empty"},
		{map[string]any{"goals": []any{"ok", 3, ""}}, "goal_item_invalid"},
		{map[string]any{"goals": []any{strings.Repeat("x", DefaultLimits.MaxGoalText+1)}}, "goal_text_too_long"},
	}
	for _, c := range cases {
		if d, isErr := call(t, fg, c.args); !isErr || d["error_code"] != c.code {
			t.Errorf("%v: %v", c.args, d)
		}
	}
	if d, isErr := call(t, fg, map[string]any{"goals": []any{"a", map[string]any{"text": "b"}, map[string]any{"goal": "c"}}}); isErr || d["goal_count"] != 3 {
		t.Fatalf("valid: %v", d)
	}
	c := f.Context()
	if c.Goals.ActiveID != "gol_001" || c.Goals.Goals[0].Status != GoalActive || c.Goals.Revision != 1 || c.Goals.Goals[2].Text != "c" {
		t.Fatalf("list %+v", c.Goals)
	}
}

func TestLimitsAcceptAtLimitRejectAbove(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a"}})
	ag := tool(t, spec(t, f).Tools, "append_goal")
	if _, isErr := call(t, ag, map[string]any{"goal": strings.Repeat("y", DefaultLimits.MaxGoalText)}); isErr {
		t.Fatal("text at the limit refused")
	}
	if d, isErr := call(t, ag, map[string]any{"goal": strings.Repeat("y", DefaultLimits.MaxGoalText+1)}); !isErr || d["error_code"] != "goal_text_too_long" {
		t.Fatalf("over the limit: %v", d)
	}
	small := DefaultLimits
	small.MaxGoals = 2
	g, _ := New("x", workflow.StartOptions{Goals: []string{"a", "b"}}, small)
	if d, isErr := call(t, tool(t, spec(t, g).Tools, "append_goal"), map[string]any{"goal": "c"}); !isErr || d["error_code"] != "goal_list_limit_reached" {
		t.Fatalf("goal limit: %v", d)
	}
}

func TestInsertKeepsActiveAndIDs(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b"}})
	tools := spec(t, f).Tools
	ins := tool(t, tools, "insert_goal")
	for _, bad := range []int{-1, 3} {
		if d, isErr := call(t, ins, map[string]any{"index": bad, "goal": "z"}); !isErr || d["error_code"] != "goal_index_invalid" {
			t.Fatalf("index %d: %v", bad, d)
		}
	}
	d, isErr := call(t, ins, map[string]any{"index": 0, "goal": "first"})
	if isErr || d["active_goal_id"] != "gol_001" || d["index"] != 0 || d["active_goal_index"] != 1 {
		t.Fatalf("insert 0: %v", d)
	}
	if d, isErr := call(t, ins, map[string]any{"index": 3, "goal": "last"}); isErr || d["index"] != 3 {
		t.Fatalf("insert len: %v", d)
	}
	c := f.Context()
	var ids []string
	for _, g := range c.Goals.Goals {
		ids = append(ids, g.ID+":"+g.Text)
	}
	if strings.Join(ids, ",") != "gol_003:first,gol_001:a,gol_002:b,gol_004:last" {
		t.Fatalf("order %v", ids)
	}
	if c.Goals.ActiveID != "gol_001" || c.Goals.Revision != 3 || len(c.Goals.Receipts) != 3 {
		t.Fatalf("active %s rev %d receipts %d", c.Goals.ActiveID, c.Goals.Revision, len(c.Goals.Receipts))
	}
	if r := c.Goals.Receipts[1]; r.Operation != "insert" || r.Source != "model" || r.Phase != "implement_goal" {
		t.Fatalf("receipt %+v", r)
	}
}

func TestPersistFailureRollsBackExactly(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b"}})
	before := f.Context()
	f.SetPersist(func(json.RawMessage) error { return errors.New("disk full") })
	d, isErr := call(t, tool(t, spec(t, f).Tools, "append_goal"), map[string]any{"goal": "c"})
	if !isErr || d["error_code"] != "goal_store_unavailable" {
		t.Fatalf("%v", d)
	}
	if after := f.Context(); !reflect.DeepEqual(before.Goals, after.Goals) {
		t.Fatalf("not rolled back:\n%+v\n%+v", before.Goals, after.Goals)
	}
	f.SetPersist(func(json.RawMessage) error { return errors.New("lost owner claim") })
	if d, _ := call(t, tool(t, spec(t, f).Tools, "append_goal"), map[string]any{"goal": "c"}); d["error_code"] != "goal_owner_conflict" {
		t.Fatalf("%v", d)
	}
}

func TestMutationRefusedOutsideGoalPhases(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a"}})
	ag := tool(t, spec(t, f).Tools, "append_goal")
	f.c.State = Summarize
	if d, isErr := call(t, ag, map[string]any{"goal": "x"}); !isErr || d["error_code"] != "goal_mutation_unavailable_phase" {
		t.Fatalf("%v", d)
	}
}

func TestVerifyAndCompleteWorkflow(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b"}})
	gi := tool(t, spec(t, f).Tools, "goal_implemented")
	if d, isErr := call(t, gi, map[string]any{"summary": "", "files": []string{}}); !isErr || d["error_code"] != "summary_empty" {
		t.Fatalf("%v", d)
	}
	if d, isErr := call(t, gi, map[string]any{"summary": "s", "files": make([]string, 0)}); isErr || d["attempts"] != 1 {
		t.Fatalf("%v", d)
	}
	if f.Phase() != "verify_goal" {
		t.Fatal("goal_implemented did not move the phase")
	}
	_, _ = f.After(completed("t"))
	vs := spec(t, f)
	if vs.Phase != "verify_goal" || !strings.Contains(vs.Input, "Verify goal 1 of 2: a") {
		t.Fatalf("verify spec %q", vs.Input)
	}
	vg := tool(t, vs.Tools, "verify_goal")
	if d, isErr := call(t, vg, map[string]any{"satisfied": true, "evidence": ""}); !isErr || d["error_code"] != "evidence_empty" {
		t.Fatalf("%v", d)
	}
	if d, isErr := call(t, vg, map[string]any{"satisfied": false, "evidence": "tests fail"}); isErr || d["satisfied"] != false {
		t.Fatalf("%v", d)
	}
	_, _ = f.After(completed("t"))
	is := spec(t, f)
	if is.Phase != "implement_goal" || !strings.Contains(is.Input, "tests fail") || !strings.Contains(is.Input, "Prior attempts for this goal: 1") {
		t.Fatalf("retry input %q", is.Input)
	}
	// Summarize with an unresolved goal is refused.
	f.c.State = Summarize
	cw := tool(t, f.tools(Summarize), "complete_workflow")
	if d, isErr := call(t, cw, map[string]any{"summary": "s", "files": []string{}}); !isErr || d["error_code"] != "pending_goals" {
		t.Fatalf("%v", d)
	}
}

func TestAttemptsIdleWorkingAndGiveUp(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{})
	for i := 1; i < MaxAttempts; i++ {
		if v, _ := f.After(completed("t")); v != (workflow.Verdict{}) || f.Phase() != "clarify" || f.Attempt() != i+1 {
			t.Fatalf("idle %d: %+v %s %d", i, v, f.Phase(), f.Attempt())
		}
		if s := spec(t, f); !strings.Contains(s.Input, fmt.Sprintf("You have not called complete_clarification(notes) (retry %d of %d)", i+1, MaxAttempts)) {
			t.Fatalf("idle reminder %q", s.Input)
		}
	}
	v, _ := f.After(completed("t"))
	if v.Ask == nil || !strings.Contains(v.Ask.Question, "clarify phase ended 5 times without calling complete_clarification()") {
		t.Fatalf("give up: %+v", v)
	}
	for _, o := range v.Ask.Options {
		if o.Label == GiveUpSkip {
			t.Fatal("Skip this goal offered in clarify")
		}
	}
	// Keep trying: a fresh budget, up to MaxContinues times.
	for c := 1; c <= MaxContinues; c++ {
		if v, _ := f.Decide(GiveUpKeep); v != (workflow.Verdict{}) || f.Attempt() != 1 || f.c.Attempts.Continues != c {
			t.Fatalf("keep %d: %+v", c, v)
		}
		for i := 0; i < MaxAttempts-1; i++ {
			_, _ = f.After(completed("t"))
		}
		v, _ = f.After(completed("t"))
		if c < MaxContinues && v.Ask == nil {
			t.Fatalf("continue %d: no question", c)
		}
	}
	if v.Fail != "gave_up" || v.Ask != nil {
		t.Fatalf("after %d continues: %+v", MaxContinues, v)
	}
	if !strings.Contains(f.c.FailReason, "ended 5 times") {
		t.Fatalf("reason %q", f.c.FailReason)
	}
	f.Resumed()
	if f.Attempt() != 1 || f.c.FailReason != "" {
		t.Fatal("resume does not give a fresh budget")
	}
	// Working attempts have their own, larger budget and reminder.
	w := newFlow(t, workflow.StartOptions{Goals: []string{"a"}})
	worked := workflow.PhaseOutcome{State: core.TaskFailed, Error: "max turns reached: 25/25", ToolsRan: 7}
	for i := 1; i < 3*MaxAttempts; i++ {
		if v, _ := w.After(worked); v != (workflow.Verdict{}) {
			t.Fatalf("working %d: %+v", i, v)
		}
	}
	if s := spec(t, w); !strings.Contains(s.Input, "Continue the work (continuing, 15 of 15)") {
		t.Fatalf("working reminder %q", s.Input)
	}
	if w.c.Attempts.Idle != 0 {
		t.Fatal("working attempts used the idle budget")
	}
	v, _ = w.After(worked)
	if v.Ask == nil || !strings.Contains(v.Ask.Question, "kept working for 15 attempts") {
		t.Fatalf("working give up %+v", v)
	}
	// Skip this goal: the active goal is skipped and the run goes on.
	if v, err := w.Decide(GiveUpSkip); err != nil || v != (workflow.Verdict{}) || w.Phase() != "summarize" || w.c.Goals.Goals[0].Status != GoalSkipped {
		t.Fatalf("skip: %+v %v %s", v, err, w.Phase())
	}
	// Other outcomes.
	o := newFlow(t, workflow.StartOptions{})
	if v, _ := o.After(workflow.PhaseOutcome{State: core.TaskCancelled}); v.Pause != "cancelled" || o.Attempt() != 1 {
		t.Fatalf("cancel %v", v)
	}
	// The text is the executor's (server.taskPermissionSettings).
	if v, _ := o.After(workflow.PhaseOutcome{State: core.TaskFailed, Error: "nothing was run, because the permission rules of a settings file cannot be read: x"}); v.Pause != "settings_unreadable" || o.Attempt() != 1 {
		t.Errorf("unreadable settings: %+v", v)
	}
	if v, _ := o.After(workflow.PhaseOutcome{State: core.TaskFailed, Error: "provider: 429 rate limit"}); v.Pause != "rate_limited" || o.Attempt() != 1 {
		t.Fatalf("rate limit %v", v)
	}
	if v, _ := o.After(workflow.PhaseOutcome{State: core.TaskFailed, Error: "provider down", ToolsRan: 3}); v != (workflow.Verdict{}) || o.c.Attempts.Idle != 1 || o.c.Attempts.LastError != "provider down" {
		t.Fatalf("failure counts idle: %v %+v", v, o.c.Attempts)
	}
	if v, _ := o.After(workflow.PhaseOutcome{State: core.TaskCompleted, Person: true}); v != (workflow.Verdict{}) || o.Attempt() != 2 {
		t.Fatalf("person %v", v)
	}
	// Any other answer stops.
	if v, _ := o.Decide("something else"); v.Fail != "gave_up" {
		t.Fatalf("other answer %v", v)
	}
}

func TestPersonCRUD(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b", "c"}})
	rev := f.Context().Goals.Revision
	stale := rev - 1
	if _, err := f.AddGoal("x", nil, &stale); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("stale: %v", err)
	}
	r, err := f.AddGoal("d", nil, &rev)
	if err != nil || r.Source != "person" {
		t.Fatalf("add: %v %+v", err, r)
	}
	if _, err := f.EditGoal("gol_001", "a2", nil); err == nil || !strings.Contains(err.Error(), "goal_not_editable") {
		t.Fatalf("edit active: %v", err)
	}
	if _, err := f.EditGoal("gol_002", "b2", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.MoveGoal("gol_001", 3, nil); err != nil {
		t.Fatal(err)
	}
	c := f.Context()
	if c.Goals.ActiveID != "gol_001" || c.Goals.Goals[3].ID != "gol_001" || c.Goals.Goals[0].Text != "b2" {
		t.Fatalf("after move %+v", c.Goals.Goals)
	}
	if c.Goals.Goals[4-1].CreatedBy != "person" && c.Goals.Goals[2].CreatedBy != "person" {
		t.Fatal("created_by person missing")
	}
}

func TestValidateInvariants(t *testing.T) {
	good := GoalList{Goals: []Goal{{ID: "g1", Text: "a", Status: GoalActive}, {ID: "g2", Text: "b", Status: GoalPending}}, ActiveID: "g1", Revision: 2,
		Receipts: []MutationReceipt{{Revision: 1, GoalID: "g1"}, {Revision: 2, GoalID: "g2"}}}
	if err := good.Validate(DefaultLimits); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(l *GoalList){
		"duplicate id":      func(l *GoalList) { l.Goals[1].ID = "g1" },
		"empty text":        func(l *GoalList) { l.Goals[1].Text = " " },
		"two active":        func(l *GoalList) { l.Goals[1].Status = GoalActive },
		"active id wrong":   func(l *GoalList) { l.ActiveID = "g2" },
		"active terminal":   func(l *GoalList) { l.Goals[0].Status = GoalVerified },
		"request inactive":  func(l *GoalList) { l.Goals[1].ControlRequest = &ControlRequest{} },
		"receipt order":     func(l *GoalList) { l.Receipts[1].Revision = 1 },
		"receipt ahead":     func(l *GoalList) { l.Receipts[1].Revision = 3 },
		"receipt unknown":   func(l *GoalList) { l.Receipts[0].GoalID = "nope" },
		"unknown status":    func(l *GoalList) { l.Goals[1].Status = "odd" },
		"missing active id": func(l *GoalList) { l.ActiveID = "" },
	}
	for name, mut := range bad {
		l := good.clone()
		mut(&l)
		if err := l.Validate(DefaultLimits); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestRenderWindowsLongLists(t *testing.T) {
	goals := make([]string, 100)
	for i := range goals {
		goals[i] = fmt.Sprintf("goal %d", i+1)
	}
	f := newFlow(t, workflow.StartOptions{Goals: goals})
	c := f.Context()
	out := c.Goals.Render(false)
	if !strings.Contains(out, "… 79 later goals") || strings.Contains(out, "goal 22\n") {
		t.Fatalf("window:\n%s", out)
	}
	if all := c.Goals.Render(true); !strings.Contains(all, "100. [gol_100] [pending] goal 100") {
		t.Fatal("all")
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a", "b"}})
	raw, _ := f.Snapshot()
	g, err := Restore(raw, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Context(), g.Context()) {
		t.Fatal("round trip differs")
	}
	if _, err := Restore([]byte(`{"version":99}`), DefaultLimits); err == nil {
		t.Fatal("unknown version accepted")
	}
	if _, err := Restore([]byte(`{"version":1,"state":"implement_goal","goals":{"goals":[{"goal_id":"a","text":"x","status":"active"}],"revision":0}}`), DefaultLimits); err == nil {
		t.Fatal("invalid list accepted")
	}
}

// -race: concurrent model and person mutations give strictly increasing
// revisions with no lost update.
func TestConcurrentMutations(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"a"}})
	var mu sync.Mutex
	n := 0
	f.newID = func() string { mu.Lock(); defer mu.Unlock(); n++; return fmt.Sprintf("gol_c%d", n) }
	ag := tool(t, spec(t, f).Tools, "append_goal")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func(i int) { defer wg.Done(); call(t, ag, map[string]any{"goal": fmt.Sprint("m", i)}) }(i)
		go func(i int) {
			defer wg.Done()
			f.lk.Lock() // person mutations run under the run lock (Driver.WithRun)
			defer f.lk.Unlock()
			_, _ = f.AddGoal(fmt.Sprint("p", i), nil, nil)
		}(i)
	}
	wg.Wait()
	c := f.Context()
	if len(c.Goals.Goals) != 41 || c.Goals.Revision != 41 {
		t.Fatalf("goals %d revision %d", len(c.Goals.Goals), c.Goals.Revision)
	}
	for i := 1; i < len(c.Goals.Receipts); i++ {
		if c.Goals.Receipts[i].Revision != c.Goals.Receipts[i-1].Revision+1 {
			t.Fatal("revisions not strictly increasing")
		}
	}
}

// PRD-026: settings reach the run: the attempt budget, per-phase models,
// and goal-list limits that a restart keeps.
func TestStartOptionsFromSettings(t *testing.T) {
	lim := LimitsFrom(workflow.GoalLimits{MaxGoals: 2, MaxGoalText: 10})
	f, err := New("ship it", workflow.StartOptions{MaxPhaseAttempts: 2, Models: map[string]string{"clarify": "small", "summarize": ""}, Goals: []string{"one", "two"}}, lim)
	if err != nil {
		t.Fatal(err)
	}
	c := f.Context()
	if c.Attempts.IdleLimit != 2 || c.Limits == nil || c.Limits.MaxGoals != 2 || len(c.Models) != 1 {
		t.Fatalf("context %+v limits %+v models %v", c.Attempts, c.Limits, c.Models)
	}
	if _, err := New("x", workflow.StartOptions{Goals: []string{"a", "b", "c"}}, lim); err == nil {
		t.Fatal("three goals accepted under a limit of two")
	}
	g, _ := New("clarify first", workflow.StartOptions{Models: map[string]string{"clarify": "small"}}, DefaultLimits)
	spec, err := g.Spec()
	if err != nil || spec.Model != "small" {
		t.Fatalf("spec model %q %v", spec.Model, err)
	}
	if g.Context().Limits != nil {
		t.Fatal("default limits stored")
	}
	raw, _ := f.Snapshot()
	r, err := Restore(raw, DefaultLimits)
	if err != nil || r.lim.MaxGoals != 2 || r.Context().Attempts.IdleLimit != 2 {
		t.Fatalf("restore: %v %+v", err, r.lim)
	}
	if info := PhaseInfo(&c); info["attempt_limit"] != 2 {
		t.Fatalf("phase info %v", info)
	}
}
