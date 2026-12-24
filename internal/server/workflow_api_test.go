package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/workflow/goalflow"
)

func (f *flowServer) client(t *testing.T) *client.Client {
	t.Helper()
	hs := httptest.NewServer(f.s.Handler())
	t.Cleanup(hs.Close)
	return client.New(hs.URL)
}

// events reads the run's events until one of type until appears.
func runEvents(t *testing.T, c *client.Client, runID, until string) []*core.Event {
	t.Helper()
	var all []*core.Event
	var after int64
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		evs, err := c.WorkflowRunEvents(context.Background(), runID, after, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range evs {
			all = append(all, e)
			after = e.Seq
			if e.Type == until {
				return all
			}
		}
	}
	t.Fatalf("no %s event; got %v", until, types(all))
	return nil
}

func types(evs []*core.Event) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.Type
	}
	return out
}

// S7 over HTTP: start a run through the API, follow its events, and get the
// documented sequence; the run record and the goal list read back.
func TestWorkflowAPIRunAndEvents(t *testing.T) {
	script := model.NewScript(
		step("clarify", tc("complete_clarification", map[string]any{"notes": "nothing to ask"})),
		step("decide_goals", tc("finalize_goals", map[string]any{"goals": []string{"first", "second"}})),
		implemented("a"), verified(false),
		implemented("b"), verified(true),
		step("implement_goal", tc("append_goal", map[string]any{"goal": "third"}),
			tc("goal_implemented", map[string]any{"summary": "c", "files": []string{"x.go"}}), tc("bash", map[string]any{"command": "true"})),
		verified(true),
		implemented("d"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "all done", "files": []string{"x.go"}})),
	)
	f := newFlowServer(t, script, true)
	c := f.client(t)
	ctx := context.Background()
	infos, err := c.ListWorkflows(ctx)
	if err != nil || len(infos) != 1 || infos[0].Name != "goal_flow" || len(infos[0].Phases) != 5 {
		t.Fatalf("catalog %+v %v", infos, err)
	}
	if _, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "  "}); client.ErrorCode(err) != "intent_empty" {
		t.Fatalf("empty intent: %v", err)
	}
	run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "two things"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "again"}); !client.IsWorkflowRunActive(err) {
		t.Fatalf("second start: %v", err)
	}
	evs := runEvents(t, c, run.ID, "workflow.completed")
	got := strings.Join(types(evs), " ")
	want := strings.Join([]string{
		"workflow.started", "workflow.phase", // clarify
		"workflow.transition", "workflow.phase", // → decide
		"goal.list_initialized", "workflow.transition", "workflow.phase", // → implement 1
		"workflow.transition", "workflow.phase", // → verify 1
		"workflow.transition", "workflow.phase", // not satisfied → implement 1
		"workflow.transition", "workflow.phase", // → verify 1
		"goal.verified", "workflow.transition", "workflow.phase", // → implement 2
		"goal.list_mutated", "workflow.transition", "workflow.phase", // append, → verify 2
		"goal.verified", "workflow.transition", "workflow.phase", // → implement 3
		"workflow.transition", "workflow.phase",
		"goal.verified", "workflow.transition", "workflow.phase", // → summarize
		"workflow.transition", "workflow.completed",
	}, " ")
	if got != want {
		t.Fatalf("event order\n got %s\nwant %s", got, want)
	}
	for _, e := range evs {
		if e.Data["workflow_run_id"] != run.ID || e.SessionID != f.sess.ID {
			t.Fatalf("common fields missing: %+v", e)
		}
	}
	// Payload spot checks.
	if e := evs[9]; e.Data["satisfied"] != false || e.Data["from"] != "verify_goal" {
		t.Fatalf("not satisfied: %v", e.Data)
	}
	if e := evs[13]; e.Data["attempts"] != float64(2) {
		t.Fatalf("verified: %v", e.Data)
	}
	if e := evs[16]; e.Data["operation"] != "append" || e.Data["source"] != "model" || e.Data["goal_count"] != float64(3) {
		t.Fatalf("mutated: %v", e.Data)
	}
	if e := evs[len(evs)-1]; e.Data["summary"] != "all done" || e.Data["goals"].(map[string]any)["verified"] != float64(3) {
		t.Fatalf("completed: %v", e.Data)
	}
	if e := evs[1]; e.Data["phase"] != "clarify" || e.Data["task_id"] == "" || e.Data["attempt"] != float64(1) {
		t.Fatalf("phase: %v", e.Data)
	}
	got2, err := c.GetWorkflowRun(ctx, run.ID)
	if err != nil || got2.State != core.WorkflowCompleted || len(got2.Context) == 0 {
		t.Fatalf("get %+v %v", got2, err)
	}
	runs, err := c.ListSessionWorkflows(ctx, f.sess.ID, "completed")
	if err != nil || len(runs) != 1 {
		t.Fatalf("list %v %v", runs, err)
	}
	gl, err := c.Goals(ctx, run.ID)
	if err != nil || len(gl.Goals) != 3 || gl.Revision == 0 || len(gl.Receipts) == 0 {
		t.Fatalf("goals %+v %v", gl, err)
	}
	if _, err := c.AddGoal(ctx, run.ID, gl.Revision, "late", nil); client.ErrorCode(err) != "workflow_run_finished" {
		t.Fatalf("write to a finished run: %v", err)
	}
	if _, err := c.ResumeWorkflowRun(ctx, run.ID); client.ErrorCode(err) != "workflow_run_state" {
		t.Fatalf("resume completed: %v", err)
	}
}

// A permission-mode change made while a plan-ceiling phase is running
// overrides that phase's default ceiling; without a live mode the ceiling
// still keeps clarify read-only (TestGoalFlowHappyPath).
func TestWorkflowPermissionChangeDuringPlanPhase(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	script := model.NewScript(
		model.ScriptStep{Phase: "clarify", Calls: func(model.Request) []model.ToolCall {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return []model.ToolCall{tc("bash", map[string]any{"command": "touch clarify-allowed.txt"})}
		}},
		step("clarify", tc("complete_clarification", map[string]any{"notes": "no questions"})),
		step("decide_goals", tc("finalize_goals", map[string]any{"goals": []string{"one"}})),
		implemented("one"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	c := f.client(t)
	run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "one goal"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("clarify phase never reached provider")
	}
	if err := c.SetPermissionMode(ctx, f.sess.ID, string(core.PermBypass)); err != nil {
		t.Fatal(err)
	}
	close(release)
	done := f.wait(t, run.ID, core.WorkflowCompleted)
	if len(done.PhaseTasks) != 5 {
		t.Fatalf("phase tasks = %v", done.PhaseTasks)
	}
	reqs := script.Requests()
	if len(reqs) < 2 {
		t.Fatalf("requests = %d", len(reqs))
	}
	last := reqs[1].Messages[len(reqs[1].Messages)-1]
	if last.Role != model.RoleTool || !strings.Contains(last.Content, `"exit_code":0`) {
		t.Fatalf("clarify bash after bypass: %s %q", last.Role, last.Content)
	}
	sess, err := c.GetSession(ctx, f.sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.PermissionMode != core.PermBypass {
		t.Fatalf("session mode = %q after phases, want bypass", sess.PermissionMode)
	}
}

// A mode changed during one workflow does not disable the read-only phase
// ceilings of the next workflow on the same session.
func TestWorkflowOverrideClearedForNextRun(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	script := model.NewScript(
		model.ScriptStep{Phase: "clarify", Calls: func(model.Request) []model.ToolCall {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return []model.ToolCall{tc("bash", map[string]any{"command": "touch first-allowed.txt"})}
		}},
		step("clarify", tc("complete_clarification", map[string]any{"notes": "no questions"})),
		step("decide_goals", tc("finalize_goals", map[string]any{"goals": []string{"one"}})),
		implemented("one"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "one done", "files": []string{}})),
		step("clarify", tc("bash", map[string]any{"command": "touch second-refused.txt"})),
		step("clarify", tc("complete_clarification", map[string]any{"notes": "no questions"})),
		step("decide_goals", tc("finalize_goals", map[string]any{"goals": []string{"two"}})),
		implemented("two"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "two done", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	c := f.client(t)
	first, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "first"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("first clarify never reached provider")
	}
	if err := c.SetPermissionMode(ctx, f.sess.ID, string(core.PermBypass)); err != nil {
		t.Fatal(err)
	}
	close(release)
	f.wait(t, first.ID, core.WorkflowCompleted)
	second, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "second"})
	if err != nil {
		t.Fatal(err)
	}
	f.wait(t, second.ID, core.WorkflowCompleted)
	reqs := script.Requests()
	if len(reqs) < 12 {
		t.Fatalf("requests = %d", len(reqs))
	}
	allowed := reqs[1].Messages[len(reqs[1].Messages)-1]
	if allowed.Role != model.RoleTool || !strings.Contains(allowed.Content, `"exit_code":0`) {
		t.Fatalf("first clarify bash after bypass: %s %q", allowed.Role, allowed.Content)
	}
	refused := reqs[7].Messages[len(reqs[7].Messages)-1]
	if refused.Role != model.RoleTool || !strings.Contains(strings.ToLower(refused.Content), "plan mode") {
		t.Fatalf("second clarify bash under ceiling: %s %q", refused.Role, refused.Content)
	}
}

// A mode selected before a workflow starts still respects the read-only
// phase ceilings: clarify stays in plan while implement uses the selected
// bypass mode.
func TestWorkflowStartModeStaysUnderPlanCeiling(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	script := model.NewScript(
		step("clarify", tc("bash", map[string]any{"command": "touch start-should-not-exist"})),
		step("clarify", tc("complete_clarification", map[string]any{"notes": "no questions"})),
		step("decide_goals", tc("finalize_goals", map[string]any{"goals": []string{"one"}})),
		step("implement_goal", tc("bash", map[string]any{"command": "touch implement-allowed.txt"})),
		implemented("one"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	c := f.client(t)
	if err := c.SetPermissionMode(ctx, f.sess.ID, string(core.PermBypass)); err != nil {
		t.Fatal(err)
	}
	run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "one goal"})
	if err != nil {
		t.Fatal(err)
	}
	done := f.wait(t, run.ID, core.WorkflowCompleted)
	if len(done.PhaseTasks) != 5 {
		t.Fatalf("phase tasks = %v", done.PhaseTasks)
	}
	reqs := script.Requests()
	if len(reqs) < 5 {
		t.Fatalf("requests = %d", len(reqs))
	}
	clarify := reqs[1].Messages[len(reqs[1].Messages)-1]
	if clarify.Role != model.RoleTool || !strings.Contains(strings.ToLower(clarify.Content), "plan mode") {
		t.Fatalf("clarify bash under start bypass: %s %q", clarify.Role, clarify.Content)
	}
	implement := reqs[4].Messages[len(reqs[4].Messages)-1]
	if implement.Role != model.RoleTool || !strings.Contains(implement.Content, `"exit_code":0`) {
		t.Fatalf("implement bash under bypass: %s %q", implement.Role, implement.Content)
	}
	sess, err := c.GetSession(ctx, f.sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.PermissionMode != core.PermBypass {
		t.Fatalf("session mode = %q after phases, want bypass", sess.PermissionMode)
	}
}

// Person-side goal CRUD over HTTP: If-Match required (428), stale (409),
// add/edit/move/controls, and a control of the active goal ends its turn.
func TestWorkflowAPIGoalWrites(t *testing.T) {
	script := model.NewScript(
		model.ScriptStep{Phase: "implement_goal", Block: true},
		implemented("second"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "ok", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	c := f.client(t)
	ctx := context.Background()
	run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "list", Goals: []string{"first", "second"}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(script.Requests()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	gl, err := c.Goals(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(f.s.Handler())
	defer hs.Close()
	resp, _ := http.Post(hs.URL+"/v1/workflow-runs/"+run.ID+"/goals", "application/json", strings.NewReader(`{"text":"x"}`))
	if resp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("without If-Match: %d", resp.StatusCode)
	}
	resp.Body.Close()
	if _, err := c.AddGoal(ctx, run.ID, gl.Revision-1, "x", nil); !client.IsRevisionConflict(err) {
		t.Fatalf("stale: %v", err)
	}
	one := 1
	l, err := c.AddGoal(ctx, run.ID, gl.Revision, "middle", &one)
	if err != nil || len(l.Visible()) != 3 || l.Visible()[1].Text != "middle" || l.Goal.CreatedBy != "person" {
		t.Fatalf("add %+v %v", l, err)
	}
	mid := l.Visible()[1].ID
	if l, err = c.EditGoal(ctx, run.ID, l.Revision, mid, "middle, edited"); err != nil || l.Goal.Text != "middle, edited" {
		t.Fatalf("edit %v", err)
	}
	if l, err = c.MoveGoal(ctx, run.ID, l.Revision, mid, 2); err != nil || l.Visible()[2].ID != mid {
		t.Fatalf("move %v", err)
	}
	if l, err = c.ControlGoal(ctx, run.ID, l.Revision, mid, "delete", ""); err != nil || l.Goal.Status != "deleted" || l.Goal.Reason != "by the person" {
		t.Fatalf("delete %+v %v", l, err)
	}
	if _, err = c.ControlGoal(ctx, run.ID, l.Revision, mid, "postpone", "x"); client.ErrorCode(err) != "terminal" {
		t.Fatalf("postpone deleted: %v", err)
	}
	// Skip the active goal: a request; the blocked phase turn is cancelled
	// and the run goes on with the next goal.
	first := l.ActiveGoalID
	if l, err = c.ControlGoal(ctx, run.ID, l.Revision, first, "skip", "not needed"); err != nil || !l.Requested {
		t.Fatalf("skip active %+v %v", l, err)
	}
	done := f.wait(t, run.ID, core.WorkflowCompleted)
	cx := f.context(t, done)
	if cx.Goals.Goals[0].Status != "skipped" || cx.Goals.Goals[0].Reason != "not needed" {
		t.Fatalf("%+v", cx.Goals.Goals[0])
	}
	evs := runEvents(t, c, run.ID, "workflow.completed")
	var seen []string
	for _, e := range evs {
		if strings.HasPrefix(e.Type, "goal.") {
			seen = append(seen, fmt.Sprintf("%s:%v:%v", e.Type, e.Data["operation"], e.Data["source"]))
		}
	}
	if got := strings.Join(seen, " "); !strings.Contains(got, "goal.list_mutated:insert:person goal.list_mutated:edit:person goal.list_mutated:move:person goal.plan_mutated:delete:person goal.control_requested:skip:person goal.plan_mutated:skip:person") {
		t.Fatalf("goal events %s", got)
	}
}

// Pause, resume and cancel over HTTP; the control socket's workflow op.
func TestWorkflowAPIPauseResumeCancel(t *testing.T) {
	script := model.NewScript(model.ScriptStep{Phase: "clarify", Block: true})
	f := newFlowServer(t, script, true)
	c := f.client(t)
	ctx := context.Background()
	run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "x"})
	if err != nil {
		t.Fatal(err)
	}
	cs := &controlSockets{srv: f.s}
	resp := cs.handle(ctx, f.sess.ID, ctlsock.Request{Op: "workflow"})
	if !resp.OK || resp.Workflow == nil || resp.Workflow.Phase != "clarify" || resp.Workflow.State != "running" {
		t.Fatalf("ctlsock %+v", resp)
	}
	runEvents(t, c, run.ID, "workflow.phase") // a pause may come before it
	p, err := c.PauseWorkflowRun(ctx, run.ID, "")
	if err != nil || p.State != core.WorkflowPaused || p.PauseReason != "person" {
		t.Fatalf("pause %+v %v", p, err)
	}
	if _, err := c.PauseWorkflowRun(ctx, run.ID, ""); client.ErrorCode(err) != "workflow_run_state" {
		t.Fatalf("pause twice: %v", err)
	}
	if r, err := c.ResumeWorkflowRun(ctx, run.ID); err != nil || r.State != core.WorkflowRunning {
		t.Fatalf("resume %v", err)
	}
	if r, err := c.CancelWorkflowRun(ctx, run.ID); err != nil || r.State != core.WorkflowCancelled {
		t.Fatalf("cancel %v", err)
	}
	evs := runEvents(t, c, run.ID, "workflow.cancelled")
	if got := strings.Join(types(evs), " "); got != "workflow.started workflow.phase workflow.paused workflow.resumed workflow.cancelled" {
		t.Fatalf("events %s", got)
	}
	resp = cs.handle(ctx, f.sess.ID, ctlsock.Request{Op: "workflow"})
	if !resp.OK || resp.Workflow != nil {
		t.Fatalf("after cancel %+v", resp)
	}
	if _, err := c.GetWorkflowRun(ctx, "wfr_nope"); !client.IsNotFound(err) {
		t.Fatalf("unknown run: %v", err)
	}
}

// S7's inbox note: a person's change during a phase reaches the running
// turn at its next tool boundary.
func TestWorkflowPersonChangeNotesRunningTurn(t *testing.T) {
	script := model.NewScript(
		step("implement_goal", tc("bash", map[string]any{"command": "sleep 1"})),
		implemented("a"), verified(true),
		implemented("b"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "ok", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	c := f.client(t)
	ctx := context.Background()
	run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "x", Goals: []string{"first"}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(script.Requests()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	gl, _ := c.Goals(ctx, run.ID)
	if _, err := c.AddGoal(ctx, run.ID, gl.Revision, "second", nil); err != nil {
		t.Fatal(err)
	}
	f.wait(t, run.ID, core.WorkflowCompleted)
	reqs := script.Requests()
	found := false
	for _, m := range reqs[1].Messages {
		if strings.Contains(m.Content, "[goal-flow] The person changed the goal list") && strings.Contains(m.Content, "append") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the running turn was not told: %+v", reqs[1].Messages[len(reqs[1].Messages)-1])
	}
}

// S8: cancelling the phase task (esc) pauses the run with no attempt
// counted; resume runs the same phase again.
func TestWorkflowCancelPhasePausesWithoutAttempt(t *testing.T) {
	script := model.NewScript(
		model.ScriptStep{Phase: "implement_goal", Block: true},
		implemented("a"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "ok", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	c := f.client(t)
	ctx := context.Background()
	run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "x", Goals: []string{"only"}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(script.Requests()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	r, _ := c.GetWorkflowRun(ctx, run.ID)
	if err := c.CancelTask(ctx, r.PhaseTaskID); err != nil {
		t.Fatal(err)
	}
	paused := f.wait(t, run.ID, core.WorkflowPaused)
	if paused.PauseReason != "cancelled" || paused.Attempt != 1 || paused.Phase != "implement_goal" {
		t.Fatalf("%+v", paused)
	}
	if _, err := c.ResumeWorkflowRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	done := f.wait(t, run.ID, core.WorkflowCompleted)
	if cx := f.context(t, done); cx.Goals.Goals[0].Attempts != 1 {
		t.Fatalf("attempts %d", cx.Goals.Goals[0].Attempts)
	}
}

// A PATCH during a phase applies at its next tool boundary and remains the
// session's choice when later phase tasks inherit an older execution config.
func TestWorkflowPermissionPatchSurvivesPhases(t *testing.T) {
	for _, mode := range []core.PermissionMode{core.PermPlan, core.PermBypass} {
		t.Run(string(mode), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			entered, release := make(chan struct{}), make(chan struct{})
			script := model.NewScript(
				model.ScriptStep{Phase: "implement_goal", Calls: func(model.Request) []model.ToolCall {
					close(entered)
					select {
					case <-release:
					case <-ctx.Done():
					}
					return []model.ToolCall{tc("bash", map[string]any{"command": "touch during-phase.txt"})}
				}},
				implemented("first"),
				step("verify_goal", tc("bash", map[string]any{"command": "touch later-phase.txt"})),
				verified(true),
				step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{}})),
			)
			f := newFlowServer(t, script, true)
			c := f.client(t)
			run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "one goal", Goals: []string{"first"}})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("phase never reached provider")
			}
			if err := c.SetPermissionMode(ctx, f.sess.ID, string(mode)); err != nil {
				t.Fatal(err)
			}
			close(release)
			done := f.wait(t, run.ID, core.WorkflowCompleted)
			if len(done.PhaseTasks) != 3 {
				t.Fatalf("phase tasks = %v, want implement, verify, summarize", done.PhaseTasks)
			}
			for _, name := range []string{"during-phase.txt", "later-phase.txt"} {
				found := false
				for _, req := range script.Requests() {
					for _, msg := range req.Messages {
						if msg.Role == model.RoleTool && ((mode == core.PermPlan && strings.Contains(msg.Content, "Plan mode is on")) || (mode == core.PermBypass && strings.Contains(msg.Content, `"exit_code":0`))) {
							// Check the result belongs to this write rather than an older
							// refusal retained in the shared conversation.
							for _, prior := range req.Messages {
								for _, call := range prior.ToolCalls {
									if call.ID == msg.ToolCallID && strings.Contains(call.Arguments, name) {
										found = true
									}
								}
							}
						}
					}
				}
				if !found {
					t.Errorf("no expected %s tool result for %s", mode, name)
				}
			}
			sess, err := c.GetSession(ctx, f.sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			if sess.PermissionMode != mode {
				t.Fatalf("session mode = %q after later phases, want %s", sess.PermissionMode, mode)
			}
		})
	}
}

// Card #413: an ask rule holds in the phases of a workflow in bypass mode.
func TestWorkflowAskRuleInBypass(t *testing.T) {
	script := model.NewScript(
		step("implement_goal", tc("bash", map[string]any{"command": "touch phase.txt"})),
		implemented("first"),
		verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	writeSettings(t, os.Getenv("ONLYBASH_HOME"), `{"permissions":{"ask":["Bash(touch *)"]}}`)
	c := f.client(t)
	if err := c.SetPermissionMode(t.Context(), f.sess.ID, string(core.PermBypass)); err != nil {
		t.Fatal(err)
	}
	run, err := c.StartWorkflow(t.Context(), f.sess.ID, client.StartWorkflowRequest{Intent: "one goal", Goals: []string{"first"}})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		pending, err := f.st.ListApprovals(t.Context(), "", core.ApprovalPending)
		if err != nil || time.Now().After(deadline) {
			t.Fatal("nothing asked", err)
		}
		if len(pending) > 0 {
			if !strings.HasPrefix(pending[0].Detail, "touch phase.txt\n") {
				t.Fatalf("asked about %q", pending[0].Detail)
			}
			if err := f.st.AnswerApproval(t.Context(), pending[0].ID, map[string]string{pending[0].Detail: "Yes"}, "test", core.Now()); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	f.wait(t, run.ID, core.WorkflowCompleted)
}

// S64-10 and the acceptance cases over HTTP, with the real executor: string
// and object goals start a run; a failing check sends the goal back; check
// writes need a current If-Match; the check is the person's.
func TestWorkflowGoalChecks(t *testing.T) {
	script := model.NewScript(
		implemented("first"), verified(true), // the check fails
		step("implement_goal", tc("bash", map[string]any{"command": "echo hi > made.txt"}), tc("goal_implemented", map[string]any{"summary": "s", "files": []string{"made.txt"}})),
		verified(true),
		model.ScriptStep{Phase: "implement_goal", Block: true},
	)
	f := newFlowServer(t, script, true)
	hs := httptest.NewServer(f.s.Handler())
	defer hs.Close()
	send := func(method, path, ifMatch, body string) (int, map[string]any) {
		t.Helper()
		req, err := http.NewRequest(method, hs.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	start := "/v1/sessions/" + f.sess.ID + "/workflows"
	for _, bad := range []string{
		`{"intent":"x","goals":[{"text":"a","check":{"command":"true","source":"model"}}]}`,
		`{"intent":"x","goals":[{"text":"a","check":{"command":""}}]}`,
		`{"intent":"x","goals":[{"text":"a","check":{"command":"true","timeout_seconds":0}}]}`,
		`{"intent":"x","goals":[{"text":"a","chek":{"command":"true"}}]}`,
		`{"intent":"x","goals":[7]}`,
	} {
		if code, out := send("POST", start, "", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", bad, code, out)
		}
	}
	code, out := send("POST", start, "", `{"intent":"x","goals":[{"text":"first","check":{"command":"cat made.txt","timeout_seconds":20}},"second"]}`)
	if code != http.StatusCreated {
		t.Fatalf("start %d %v", code, out)
	}
	runID := out["workflow_run_id"]
	if runID == nil {
		runID = out["id"]
	}
	id := fmt.Sprint(runID)
	c := f.client(t)
	ctx := context.Background()
	var gl *client.GoalList
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var err error
		if gl, err = c.Goals(ctx, id); err != nil {
			t.Fatal(err)
		}
		if gl.Goals[0].Status == "verified" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	g := gl.Goals[0]
	if g.Status != "verified" || g.Attempts != 2 || g.Check.Source != "person" || g.CheckOutcome() != "passed" || g.CheckResult.OutputTail != "hi" {
		t.Fatalf("%+v %+v %+v", g, g.Check, g.CheckResult)
	}
	evs, err := c.WorkflowRunEvents(ctx, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for _, e := range evs {
		if strings.HasPrefix(e.Type, "goal.") {
			seen = append(seen, strings.TrimSpace(fmt.Sprintf("%s %v", e.Type, e.Data["exit_code"])))
		}
	}
	want := "goal.list_initialized <nil>|goal.check_started <nil>|goal.check_finished 1|goal.check_started <nil>|goal.check_finished 0|goal.verified <nil>"
	if got := strings.Join(seen, "|"); got != want {
		t.Fatalf("events %s", got)
	}

	path := "/v1/workflow-runs/" + id + "/goals/" + gl.Goals[1].ID + "/check"
	rev := fmt.Sprint(gl.Revision)
	for _, m := range []string{"PUT", "DELETE"} {
		if code, _ := send(m, path, "", `{"command":"true"}`); code != http.StatusPreconditionRequired {
			t.Errorf("%s without If-Match: %d", m, code)
		}
		if code, out := send(m, path, fmt.Sprint(gl.Revision-1), `{"command":"true"}`); code != http.StatusConflict {
			t.Errorf("%s stale: %d %v", m, code, out)
		}
	}
	if code, out := send("PUT", path, rev, `{"command":"true","source":"model"}`); code != http.StatusBadRequest {
		t.Fatalf("source accepted: %d %v", code, out)
	}
	if code, out := send("PUT", "/v1/workflow-runs/"+id+"/goals/"+g.ID+"/check", rev, `{"command":"true"}`); code != http.StatusConflict {
		t.Fatalf("a verified goal's check: %d %v", code, out)
	}
	l, err := c.SetGoalCheck(ctx, id, gl.Revision, gl.Goals[1].ID, client.WorkflowCheck{Command: "true"}) // the active goal
	if err != nil || l.Receipt.Operation != "check_set" || l.Goal.Check.Command != "true" || *l.Goal.Check.TimeoutSeconds != 300 {
		t.Fatalf("%+v %v", l, err)
	}
	if l, err = c.ClearGoalCheck(ctx, id, l.Revision, gl.Goals[1].ID); err != nil || l.Receipt.Operation != "check_cleared" || l.Goal.Check != nil {
		t.Fatalf("%+v %v", l, err)
	}
	if l, err = c.ClearGoalCheck(ctx, id, l.Revision, gl.Goals[1].ID); err != nil || l.Receipt != nil {
		t.Fatalf("clearing twice: %+v %v", l, err)
	}
	if _, err := c.CancelWorkflowRun(ctx, id); err != nil {
		t.Fatal(err)
	}
}

// Acceptance: a long check does not hold up a pause, which stops it without
// a trace; the resumed run runs it again.
func TestWorkflowPauseDuringCheck(t *testing.T) {
	script := model.NewScript(implemented("first"), verified(true), verified(true))
	f := newFlowServer(t, script, true)
	c := f.client(t)
	ctx := context.Background()
	run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "x", Goals: []string{"first"},
		Checks: map[int]client.WorkflowCheck{0: {Command: "echo go >> started; sleep 60"}}})
	if err != nil {
		t.Fatal(err)
	}
	checks := func(n int) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			evs, err := c.WorkflowRunEvents(ctx, run.ID, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			got := 0
			for _, e := range evs {
				switch e.Type {
				case "goal.check_started":
					got++
				case "goal.check_finished", "goal.verified", "workflow.phase_retry":
					t.Fatalf("a stopped check left %s", e.Type)
				}
			}
			if got == n {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("check %d did not start", n)
	}
	checks(1)
	for try := 1; ; try++ { // a pause of the machine can make one try late
		begin := time.Now()
		if _, err := c.PauseWorkflowRun(ctx, run.ID, ""); err != nil {
			t.Fatal(err)
		}
		took := time.Since(begin)
		r := f.wait(t, run.ID, core.WorkflowPaused) // the phase task ends too
		if g := f.context(t, r).Goals.Goals[0]; r.Phase != "verify_goal" || g.CheckResult != nil || g.Status != goalflow.GoalActive {
			t.Fatalf("%s %+v", r.Phase, g)
		}
		if _, err := c.ResumeWorkflowRun(ctx, run.ID); err != nil {
			t.Fatal(err)
		}
		checks(try + 1)
		if took <= time.Second {
			break
		}
		if try == 3 {
			t.Fatalf("pause took %s, and over 1 s twice before", took)
		}
	}
	if _, err := c.CancelWorkflowRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	r := f.waitTaskEnd(t, run.ID) // long before the 60 s of the check
	if f.context(t, r).Goals.Goals[0].CheckResult != nil {
		t.Fatalf("the cancelled check left a result: %s", r.Context)
	}
}

// waitTaskEnd waits until the cancelled run's last phase task has ended.
func (f *flowServer) waitTaskEnd(t *testing.T, id string) *core.WorkflowRun {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		r, err := f.s.Workflows().Get(id)
		if err != nil {
			t.Fatal(err)
		}
		task, err := f.st.GetTask(context.Background(), r.PhaseTasks[len(r.PhaseTasks)-1])
		if err == nil && task.State.Terminal() {
			return r
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the phase task did not end")
	return nil
}

// Card #126: a run whose session is deleted at its end cannot be paused; a
// deleted session takes its run and its shells along.
func TestWorkflowNoPersistence(t *testing.T) {
	f := newFlowServer(t, model.NewScript(
		model.ScriptStep{Phase: "implement_goal", ToolCalls: []model.ToolCall{{Name: "bash", Arguments: `{"command":"sleep 60","run_in_background":true}`}}},
		model.ScriptStep{Phase: "implement_goal", Block: true}), true)
	c, ctx := f.client(t), context.Background()
	if err := c.SetPermissionMode(ctx, f.sess.ID, "bypassPermissions"); err != nil {
		t.Fatal(err)
	}
	run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "x", Goals: []string{"a"},
		Settings: map[string]string{"goal_flow_headless": "true", "no_session_persistence": "true"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.PauseWorkflowRun(ctx, run.ID, ""); !client.IsConflict(err) || !strings.Contains(err.Error(), "--no-session-persistence") {
		t.Fatalf("pause: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for len(f.s.shells.List(f.sess.ID)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no shell started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := c.DeleteSession(ctx, f.sess.ID); err != nil {
		t.Fatal(err)
	}
	if sh := f.s.shells.List(f.sess.ID)[0]; sh.State == "running" {
		t.Fatalf("shell %+v", sh)
	}
	if runs := f.s.workflows.List(""); len(runs) != 0 {
		t.Fatalf("runs %+v", runs)
	}
}
