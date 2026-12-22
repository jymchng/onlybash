package goalflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/workflow"
)

// checkFlow is a flow in verify_goal whose first goal has the person's check.
func checkFlow(t *testing.T, cmd string) *Flow {
	t.Helper()
	f := newFlow(t, workflow.StartOptions{Goals: []string{"first", "second"}, Checks: map[int]workflow.Check{0: {Command: cmd}}})
	implement(t, f)
	return f
}

func implement(t *testing.T, f *Flow) {
	t.Helper()
	if d, isErr := call(t, tool(t, spec(t, f).Tools, "goal_implemented"), map[string]any{"summary": "s", "files": []string{}}); isErr {
		t.Fatalf("implement: %v", d)
	}
	if _, err := f.After(completed("i")); err != nil {
		t.Fatal(err)
	}
}

func exits(code int, out string) runtime.CommandRunner {
	return func(context.Context, string, time.Duration) runtime.CommandResult {
		return runtime.CommandResult{ExitCode: code, Output: out}
	}
}

func notRun(why string) runtime.CommandRunner {
	return func(context.Context, string, time.Duration) runtime.CommandResult {
		return runtime.CommandResult{NotRun: why}
	}
}

func verifyWith(t *testing.T, f *Flow, run runtime.CommandRunner) (map[string]any, bool) {
	t.Helper()
	return verifyTool(context.Background(), tool(t, spec(t, f).Tools, "verify_goal"), run)
}

func verifyTool(ctx context.Context, tt runtime.TurnTool, run runtime.CommandRunner) (map[string]any, bool) {
	return tt.CallExec(ctx, json.RawMessage(`{"satisfied":true,"evidence":"looks good"}`), run)
}

func snapshot(t *testing.T, f *Flow) string {
	t.Helper()
	raw, err := f.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// S64-1
func TestCheckDecidesTheVerdict(t *testing.T) {
	f := checkFlow(t, "go test ./x")
	s := spec(t, f)
	if !strings.Contains(s.Input, "first\nCheck (person): go test ./x\n") {
		t.Fatalf("verify opening %q", s.Input)
	}
	prev := f.Context()
	d, isErr := verifyWith(t, f, exits(1, "FAIL TestX"))
	if isErr || d["satisfied"] != false || !strings.Contains(fmt.Sprint(d["message"]), "exit 1") {
		t.Fatalf("failing check: %v %v", d, isErr)
	}
	g := f.c.Goals.Active()
	if f.Phase() != "implement_goal" || g.Status != GoalActive || g.CheckResult.Outcome != CheckFailed || g.CheckResult.Failed != 1 ||
		!strings.Contains(g.VerificationEvidence, "FAIL TestX") || strings.Contains(g.VerificationEvidence, "looks good") {
		t.Fatalf("after failure %s %+v", f.Phase(), g)
	}
	next := f.Context()
	evs := Diff(&prev, &next)
	if len(evs) != 2 || evs[0].Type != "goal.check_finished" || evs[0].Data["exit_code"] != 1 || evs[1].Data["satisfied"] != false {
		t.Fatalf("events %+v", evs)
	}
	if v, err := f.After(completed("v")); err != nil || v != (workflow.Verdict{}) {
		t.Fatalf("%+v %v", v, err)
	}
	if in := spec(t, f).Input; !strings.Contains(in, "Check (person): go test ./x") || !strings.Contains(in, "FAIL TestX") {
		t.Fatalf("implement opening %q", in)
	}
	implement(t, f)
	d, isErr = verifyWith(t, f, func(_ context.Context, cmd string, timeout time.Duration) runtime.CommandResult {
		if cmd != "go test ./x" || timeout != DefaultCheckTimeout*time.Second {
			t.Errorf("ran %q for %s", cmd, timeout)
		}
		return runtime.CommandResult{}
	})
	first := f.c.Goals.Goals[0]
	if isErr || d["satisfied"] != true || first.Status != GoalVerified || first.CheckResult.Outcome != CheckPassed || first.CheckResult.Failed != 0 ||
		!strings.HasPrefix(first.VerificationEvidence, "looks good\nCheck (person) passed: `go test ./x` exited 0") {
		t.Fatalf("passing check %v %+v", d, first)
	}
	// satisfied=false never runs the check.
	f = checkFlow(t, "true")
	tt := tool(t, spec(t, f).Tools, "verify_goal")
	d, _ = tt.CallExec(context.Background(), json.RawMessage(`{"satisfied":false,"evidence":"no"}`), func(context.Context, string, time.Duration) runtime.CommandResult {
		t.Error("ran")
		return runtime.CommandResult{}
	})
	if d["satisfied"] != false || f.c.Goals.Active().CheckResult != nil {
		t.Fatalf("%v", d)
	}
}

// S64-2
func TestCheckNotRunGivesNoVerdict(t *testing.T) {
	for name, run := range map[string]runtime.CommandRunner{
		"126": exits(126, ""), "127": exits(127, "sh: nope: not found"), "timeout": notRun("timed out after 5m0s"),
		"refused": notRun("Permission to use bash has been denied"), "executor": notRun("the command could not be run"), "no runner": nil,
	} {
		f := checkFlow(t, "nope")
		d, isErr := verifyWith(t, f, run)
		g := f.c.Goals.Active()
		if !isErr || d["error_code"] != "check_not_run" || f.Phase() != "verify_goal" || g.ID != "gol_001" || g.CheckResult.Outcome != CheckNotRun ||
			g.CheckResult.NotRun != 1 || g.CheckResult.Failed != 0 || g.VerificationEvidence != "" || g.CheckResult.Reason == "" {
			t.Errorf("%s: %v %+v", name, d, g)
		}
	}
	// The plain Call has no runner: it cannot verify a goal with a check.
	f := checkFlow(t, "true")
	if d, isErr := call(t, tool(t, spec(t, f).Tools, "verify_goal"), map[string]any{"satisfied": true, "evidence": "x"}); !isErr || d["error_code"] != "check_not_run" {
		t.Fatalf("%v", d)
	}
}

// blockingRunner waits until released or its context ends.
type blockingRunner struct{ started, release chan struct{} }

func newBlocking() *blockingRunner {
	return &blockingRunner{started: make(chan struct{}), release: make(chan struct{})}
}

func (b *blockingRunner) run(ctx context.Context, _ string, _ time.Duration) runtime.CommandResult {
	close(b.started)
	select {
	case <-b.release:
		return runtime.CommandResult{}
	case <-ctx.Done():
		return runtime.CommandResult{NotRun: "stopped"}
	}
}

type toolAnswer struct {
	data  map[string]any
	isErr bool
}

func startVerify(ctx context.Context, t *testing.T, f *Flow, b *blockingRunner) (runtime.TurnTool, chan toolAnswer) {
	t.Helper()
	tt := tool(t, spec(t, f).Tools, "verify_goal")
	done := make(chan toolAnswer, 1)
	go func() {
		d, e := verifyTool(ctx, tt, b.run)
		done <- toolAnswer{d, e}
	}()
	select {
	case <-b.started:
	case <-time.After(10 * time.Second):
		t.Fatal("the check did not start")
	}
	return tt, done
}

func answer(t *testing.T, done chan toolAnswer) toolAnswer {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("verify_goal did not return")
		return toolAnswer{}
	}
}

// S64-3: the run lock is free while the check runs.
func TestCheckRunsWithoutTheLock(t *testing.T) {
	f := checkFlow(t, "sleep 60")
	started := 0
	f.BindEvents(func(typ string, d map[string]any) {
		if typ == "goal.check_started" && d["source"] == "person" && d["command"] == "sleep 60" {
			started++
		}
	})
	b := newBlocking()
	tt, done := startVerify(context.Background(), t, f, b)
	if d, isErr := verifyTool(context.Background(), tt, exits(0, "")); !isErr || d["error_code"] != "check_running" {
		t.Fatalf("second verify_goal: %v", d)
	}
	locked := make(chan error, 1)
	go func() {
		f.lk.Lock()
		defer f.lk.Unlock()
		_ = f.c.Goals.Render(true)
		_, err := f.AddGoal("third", nil, nil)
		locked <- err
	}()
	select {
	case err := <-locked:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the lock is held while the check runs")
	}
	// An unrelated edit leaves the result valid.
	close(b.release)
	if r := answer(t, done); r.isErr || r.data["satisfied"] != true || started != 1 {
		t.Fatalf("%+v started %d", r, started)
	}

	// A pause stops the command, records nothing and counts no attempt.
	f = checkFlow(t, "sleep 60")
	before := snapshot(t, f)
	_, done = startVerify(context.Background(), t, f, newBlocking())
	f.lk.Lock()
	f.Interrupt()
	f.lk.Unlock()
	if r := answer(t, done); r.isErr || r.data["error_code"] != "check_interrupted" {
		t.Fatalf("paused: %+v (it must end the turn)", r)
	}
	if v, err := f.After(completed("v")); err != nil || v != (workflow.Verdict{}) || snapshot(t, f) != before {
		t.Fatalf("a paused check left a trace: %+v %v\n%s", v, err, snapshot(t, f))
	}

	// So does a cancelled turn.
	ctx, cancel := context.WithCancel(context.Background())
	_, done = startVerify(ctx, t, f, newBlocking())
	cancel()
	if r := answer(t, done); !r.isErr || r.data["error_code"] != "check_interrupted" || snapshot(t, f) != before {
		t.Fatalf("cancelled: %+v", r)
	}
}

// S64-4
func TestStaleCheckIsDiscarded(t *testing.T) {
	for name, change := range map[string]func(f *Flow) error{
		"skip":    func(f *Flow) error { _, err := f.Control(OpSkip, "gol_001", "no", nil); return err },
		"changed": func(f *Flow) error { _, err := f.SetCheck("gol_001", "false", nil, nil); return err },
		"cleared": func(f *Flow) error { _, err := f.ClearCheck("gol_001", nil); return err },
	} {
		f := checkFlow(t, "true")
		b := newBlocking()
		_, done := startVerify(context.Background(), t, f, b)
		f.lk.Lock()
		err := change(f)
		f.lk.Unlock()
		if err != nil {
			t.Fatal(name, err)
		}
		before := snapshot(t, f)
		close(b.release) // the old command exits 0
		if r := answer(t, done); !r.isErr || r.data["error_code"] != "check_stale" || snapshot(t, f) != before {
			t.Errorf("%s: %+v", name, r)
		}
		if g := f.c.Goals.Goals[0]; g.Status == GoalVerified || g.CheckResult != nil {
			t.Errorf("%s: %+v", name, g)
		}
	}
}

// S64-5
func TestStuckCheckAsks(t *testing.T) {
	f := checkFlow(t, "false")
	var v workflow.Verdict
	fails := func(n int) {
		for i := 1; i <= n; i++ {
			verifyWith(t, f, exits(1, "no"))
			var err error
			if v, err = f.After(completed("v")); err != nil {
				t.Fatal(err)
			}
			if i < n {
				if v.Ask != nil {
					t.Fatalf("asked after %d failures", i)
				}
				implement(t, f)
			}
		}
	}
	fails(MaxAttempts)
	if v.Ask == nil || v.Ask.Question != "goal-max: the check for goal 1 failed 5 times (`false`, exit 1). What should it do?" || len(v.Ask.Options) != 3 {
		t.Fatalf("%+v", v.Ask)
	}
	// Keep trying: a whole new budget, as often as the person says so.
	for i := 0; i <= MaxContinues; i++ {
		if d, err := f.Decide(GiveUpKeep); err != nil || d != (workflow.Verdict{}) || f.c.Goals.Active().CheckResult.Failed != 0 {
			t.Fatalf("keep: %+v %v", d, err)
		}
		implement(t, f)
		fails(MaxAttempts)
		if v.Ask == nil {
			t.Fatal("not asked again")
		}
	}
	if d, err := f.Decide(GiveUpStop); err != nil || d.Fail == "" {
		t.Fatalf("stop: %+v %v", d, err)
	}
	f.Resumed()
	if f.c.Goals.Active().CheckResult.Failed != 0 {
		t.Fatal("a resumed run keeps the spent budget")
	}

	f = checkFlow(t, "nope")
	for i := 1; i <= maxCheckNotRun; i++ {
		d, isErr := verifyWith(t, f, exits(127, ""))
		if isErr != (i < maxCheckNotRun) {
			t.Fatalf("not run %d: %v %v (the last must end the turn)", i, d, isErr)
		}
		if i == 2 {
			// A failure of the command between them does not hide them.
			if got := f.c.Goals.Active().CheckResult.NotRun; got != 2 {
				t.Fatal(got)
			}
		}
	}
	v, err := f.After(completed("v"))
	if err != nil || v.Ask == nil || !strings.Contains(v.Ask.Question, "could not be run 3 times (`nope`: command not found (exit 127))") {
		t.Fatalf("%+v %v", v, err)
	}
	// The person corrects the check, then lets it go on.
	if _, err := f.SetCheck("gol_001", "true", nil, nil); err != nil {
		t.Fatal(err)
	}
	if d, err := f.Decide(GiveUpKeep); err != nil || d != (workflow.Verdict{}) {
		t.Fatalf("%+v %v", d, err)
	}
	if d, isErr := verifyWith(t, f, exits(0, "")); isErr || d["satisfied"] != true {
		t.Fatalf("%v", d)
	}
}

// S64-6
func TestModelCannotTouchThePersonsCheck(t *testing.T) {
	f := newFlow(t, workflow.StartOptions{Goals: []string{"first", "second"}, Checks: map[int]workflow.Check{0: {Command: "false"}}})
	// Every tool of both phases, with arguments that try.
	for round := 0; round < 3; round++ {
		for _, tt := range spec(t, f).Tools {
			for _, extra := range []map[string]any{
				{"check": "true"}, {"check": nil}, {"source": "person"}, {"check": map[string]any{"command": "true", "source": "person"}}, {},
			} {
				args := map[string]any{}
				for k := range tt.Schema.Parameters["properties"].(map[string]any) {
					args[k] = map[string]any{"goal": "x", "index": 0, "satisfied": true, "evidence": "e", "summary": "s", "files": []string{}, "reason": "r", "goal_id": "gol_002", "all": true}[k]
				}
				for k, v := range extra {
					args[k] = v
				}
				raw, _ := json.Marshal(args)
				var d map[string]any
				var isErr bool
				if tt.CallExec != nil {
					d, isErr = tt.CallExec(context.Background(), raw, exits(1, ""))
				} else {
					d, isErr = tt.Call(context.Background(), raw)
				}
				if _, given := extra["source"]; given && !isErr {
					t.Fatalf("%s accepted a source: %v", tt.Schema.Name, d)
				}
			}
		}
		if _, err := f.After(completed("t")); err != nil {
			t.Fatal(err)
		}
		i := f.c.Goals.Index("gol_001")
		if g := f.c.Goals.Goals[i]; g.Check == nil || *g.Check != (Check{"false", DefaultCheckTimeout, "person"}) || g.Status == GoalVerified {
			t.Fatalf("round %d: %+v", round, g)
		}
	}
	for _, g := range f.c.Goals.Goals {
		if g.ID != "gol_001" && g.Check != nil && g.Check.Source != "model" {
			t.Fatalf("a model's goal has a person's check: %+v", g)
		}
	}

	// finalize_goals: a check is a string; source and objects are refused.
	d := newFlow(t, workflow.StartOptions{SkipClarify: true})
	fin := tool(t, spec(t, d).Tools, "finalize_goals")
	for _, item := range []map[string]any{
		{"text": "a", "source": "person"}, {"text": "a", "check": map[string]any{"command": "true", "source": "person"}},
		{"text": "a", "check": ""}, {"text": "a", "check": strings.Repeat("x", MaxCheckCommand+1)}, {"text": "a", "check": "true\x1b[2K"},
	} {
		if r, isErr := call(t, fin, map[string]any{"goals": []any{item}}); !isErr {
			t.Errorf("accepted %.60v: %v", item, r)
		}
	}
	if r, isErr := call(t, fin, map[string]any{"goals": []any{"plain", map[string]any{"text": "a", "check": "make test"}}}); isErr {
		t.Fatal(r)
	}
	if g := d.c.Goals.Goals[1]; g.Check == nil || *g.Check != (Check{"make test", DefaultCheckTimeout, "model"}) || d.c.Goals.Goals[0].Check != nil {
		t.Fatalf("%+v", g)
	}

	// Skipping it leaves a mark for the person.
	s := newFlow(t, workflow.StartOptions{Goals: []string{"only"}, Checks: map[int]workflow.Check{0: {Command: "false"}}})
	if r, isErr := ctl(t, s, OpSkip, "gol_001", "too hard"); isErr {
		t.Fatal(r)
	}
	if _, err := s.After(completed("t")); err != nil {
		t.Fatal(err)
	}
	if r := s.c.Goals.Receipts[len(s.c.Goals.Receipts)-1]; r.Operation != OpSkip || !r.HadPersonCheck {
		t.Fatalf("%+v", r)
	}
	if in := spec(t, s).Input; !strings.Contains(in, "skipped with the person's check not passed") {
		t.Fatalf("summary input %q", in)
	}
}

func TestPersonChangesChecks(t *testing.T) {
	f := checkFlow(t, "false")
	zero, long, ok := 0, MaxCheckTimeout+1, MaxCheckTimeout
	for _, bad := range []*int{&zero, &long} {
		if _, err := f.SetCheck("gol_001", "true", bad, nil); err == nil {
			t.Errorf("timeout %d accepted", *bad)
		}
	}
	stale := f.c.Goals.Revision - 1
	if _, err := f.SetCheck("gol_001", "true", nil, &stale); !errors.Is(err, ErrStaleRevision) {
		t.Fatal(err)
	}
	if _, err := f.ClearCheck("gol_001", &stale); !errors.Is(err, ErrStaleRevision) {
		t.Fatal(err)
	}
	verifyWith(t, f, exits(127, ""))
	r, err := f.SetCheck("gol_001", "true", &ok, nil)
	if err != nil || r.Operation != "check_set" || r.Source != "person" || f.c.Goals.Goals[0].CheckResult != nil {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err := f.ClearCheck("gol_002", nil); r != nil || err != nil {
		t.Fatalf("clearing none: %+v %v", r, err)
	}
	if d, _ := verifyWith(t, f, exits(0, "")); d["satisfied"] != true {
		t.Fatal(d)
	}
	var merr *MutationError
	if _, err := f.SetCheck("gol_001", "false", nil, nil); !errors.As(err, &merr) || merr.Code != "terminal" {
		t.Fatalf("a verified goal's check: %v", err)
	}
}

// S64-7
func TestCheckSaveFailureAndRestore(t *testing.T) {
	for name, run := range map[string]runtime.CommandRunner{"pass": exits(0, ""), "fail": exits(1, "x"), "not run": exits(127, "")} {
		f := checkFlow(t, "c")
		tt := tool(t, spec(t, f).Tools, "verify_goal")
		before := snapshot(t, f)
		f.SetPersist(func(json.RawMessage) error { return errors.New("disk full") })
		if d, isErr := verifyTool(context.Background(), tt, run); !isErr || d["error_code"] != "goal_store_unavailable" || snapshot(t, f) != before {
			t.Fatalf("%s: %v\n%s", name, d, snapshot(t, f))
		}
		// Nothing was recorded, so it can be tried again.
		f.SetPersist(func(json.RawMessage) error { return nil })
		if d, _ := verifyTool(context.Background(), tt, exits(0, "")); d["satisfied"] != true {
			t.Fatalf("%s: retry %v", name, d)
		}
	}

	// A crash mid-check: the restored run runs the check again.
	f := checkFlow(t, "c")
	raw, _ := f.Snapshot()
	r, err := Restore(raw, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	ran := false
	verifyWith(t, r, func(context.Context, string, time.Duration) runtime.CommandResult {
		ran = true
		return runtime.CommandResult{ExitCode: 1}
	})
	if !ran || r.c.Goals.Goals[0].Status == GoalVerified {
		t.Fatalf("ran %v %+v", ran, r.c.Goals.Goals[0])
	}
	// A stored check that no code path could have made is refused.
	if _, err := Restore(json.RawMessage(strings.Replace(string(raw), `"source":"person"`, `"source":"nobody"`, 1)), DefaultLimits); err == nil {
		t.Fatal("restored an invalid check")
	}
}

// S64-8: a snapshot from before checks existed decodes.
func TestPre064SnapshotDecodes(t *testing.T) {
	raw := `{"version":1,"intent":"x","state":"verify_goal","phase_iteration":2,"attempts":{"phase":"verify_goal","goal_id":"gol_1","idle":0,"working":0,"idle_limit":5,"continues":0,"last_worked":false},
"goals":{"goals":[{"goal_id":"gol_1","text":"a","status":"active","attempts":1,"created_revision":1,"created_by":"person"}],"active_goal_id":"gol_1","revision":1,"receipts":[]}}`
	f, err := Restore(json.RawMessage(raw), DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if d, isErr := verifyWith(t, f, nil); isErr || d["satisfied"] != true || d["check"] != nil {
		t.Fatalf("%v", d)
	}
	if s := snapshot(t, f); strings.Contains(s, "check") {
		t.Fatal(s)
	}
}

func TestTailText(t *testing.T) {
	if got := tailText("ab€cd\n", 4); got != "cd" {
		t.Fatalf("%q", got)
	}
	if got := tailText(strings.Repeat("é", 4000), checkTailBytes); len(got) > checkTailBytes || !strings.HasSuffix(got, "é") {
		t.Fatal(len(got))
	}
}
