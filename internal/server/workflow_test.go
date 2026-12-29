package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/remote"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/workflow"
	"github.com/jymchng/onlybash/internal/workflow/goalflow"
)

type flowServer struct {
	s    *Server
	st   store.Store
	sess *core.Session
	dir  string
}

// newFlowServer is an in-process server with the memory store and a
// scripted provider (PRD-027 §1); goal-flow on unless off.
func newFlowServer(t *testing.T, p model.Provider, on bool) *flowServer {
	t.Helper()
	return newFlowServerAt(t, p, on, t.TempDir(), "")
}

// newFlowServerAt builds the server in home; statePath, when set, keeps
// the memory store in that file (the per-user daemon's store).
func newFlowServerAt(t *testing.T, p model.Provider, on bool, home, statePath string, mut ...func(*config.Config)) *flowServer {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	_ = on // goal-flow is always on since wave 3 (PRD-024)
	opts := Options{Version: "test", Provider: p, StatePath: statePath,
		Remote: remote.New(func() (map[string]config.RemoteHost, error) { return nil, nil }, "")}
	if statePath == "" {
		opts.Store = store.NewMemory()
	}
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "m1", DataDir: filepath.Join(home, "data"), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1"}
	for _, m := range mut {
		m(cfg)
	}
	s, err := New(context.Background(), cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	st := s.Store
	ctx := context.Background()
	now := core.Now()
	if old, err := st.GetSession(ctx, "ses_goal"); err == nil {
		return &flowServer{s: s, st: st, sess: old, dir: home}
	}
	agent := &core.Agent{ID: "agt_g", Name: "main", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := st.CreateAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	sess := &core.Session{ID: "ses_goal", AgentID: agent.ID, Title: "goal", MachineID: "m1",
		Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now, Version: 1, LeaseExpiry: now.Add(time.Minute)}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	return &flowServer{s: s, st: st, sess: sess, dir: home}
}

func (f *flowServer) wait(t *testing.T, id string, want core.WorkflowRunState) *core.WorkflowRun {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		r, err := f.s.Workflows().Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if r.State == want && r.PhaseTaskID == "" {
			return r
		}
		time.Sleep(10 * time.Millisecond)
	}
	r, _ := f.s.Workflows().Get(id)
	t.Fatalf("run %s phase %s reason %q, want %s", r.State, r.Phase, r.PauseReason, want)
	return nil
}

func (f *flowServer) context(t *testing.T, run *core.WorkflowRun) goalflow.Context {
	t.Helper()
	var c goalflow.Context
	if err := json.Unmarshal(run.Context, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func tc(name string, args any) model.ToolCall {
	raw, _ := json.Marshal(args)
	return model.ToolCall{Name: name, Arguments: string(raw)}
}

func step(phase string, calls ...model.ToolCall) model.ScriptStep {
	return model.ScriptStep{Phase: phase, ToolCalls: calls}
}

func implemented(s string) model.ScriptStep {
	return step("implement_goal", tc("goal_implemented", map[string]any{"summary": s, "files": []string{s + ".go"}}))
}

func verified(ok bool) model.ScriptStep {
	return step("verify_goal", tc("verify_goal", map[string]any{"satisfied": ok, "evidence": "checked"}))
}

// S1: the happy path. clarify (whose plan mode refuses a write) → three
// goals → each verified first time → summary → complete.
func TestGoalFlowHappyPath(t *testing.T) {
	script := model.NewScript(
		step("clarify", tc("bash", map[string]any{"command": "touch should-not-exist"})),
		step("clarify", tc("complete_clarification", map[string]any{"notes": "no questions were needed"})),
		step("decide_goals", tc("finalize_goals", map[string]any{"goals": []string{"one", "two", "three"}})),
		implemented("a"), verified(true),
		implemented("b"), verified(true),
		implemented("c"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "all three verified", "files": []string{"a.go", "b.go", "c.go"}})),
	)
	f := newFlowServer(t, script, true)
	run, err := f.s.Workflows().Start(context.Background(), f.sess.ID, goalflow.Name, "add three things", workflow.StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	done := f.wait(t, run.ID, core.WorkflowCompleted)
	if len(done.PhaseTasks) != 9 {
		t.Fatalf("%d phase tasks, want 9", len(done.PhaseTasks))
	}
	want := []string{"clarify", "decide_goals", "implement_goal", "verify_goal", "implement_goal", "verify_goal", "implement_goal", "verify_goal", "summarize"}
	ctx := context.Background()
	for i, id := range done.PhaseTasks {
		task, err := f.st.GetTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State != core.TaskCompleted || task.SessionID != f.sess.ID {
			t.Fatalf("task %d %s on %s", i, task.State, task.SessionID)
		}
		if task.Metadata[core.MetaWorkflowPhase] != want[i] || task.Metadata[core.MetaWorkflowRunID] != run.ID || task.Metadata[core.MetaWorkflowAttempt] != "1" {
			t.Fatalf("task %d metadata %v", i, task.Metadata)
		}
		plan := want[i] == "clarify" || want[i] == "decide_goals" || want[i] == "summarize"
		if (task.Metadata[metaModeCeiling] == string(core.PermPlan)) != plan {
			t.Fatalf("task %d (%s) ceiling %q", i, want[i], task.Metadata[metaModeCeiling])
		}
		if !strings.Contains(task.Metadata["append_system_prompt"], "[goal-flow phase: "+want[i]+"]") {
			t.Fatalf("task %d system prompt lacks its marker", i)
		}
	}
	// Plan mode refused clarify's write: the bash result says so.
	second := script.Requests()[1]
	res := second.Messages[len(second.Messages)-1]
	if res.Role != model.RoleTool || !strings.Contains(strings.ToLower(res.Content), "plan mode") {
		t.Fatalf("bash in clarify: %s %q", res.Role, res.Content)
	}
	c := f.context(t, done)
	if c.State != goalflow.Complete || c.Summary != "all three verified" || len(c.Goals.Goals) != 3 {
		t.Fatalf("context %+v", c)
	}
	for _, g := range c.Goals.Goals {
		if g.Status != goalflow.GoalVerified || g.Attempts != 1 {
			t.Fatalf("goal %+v", g)
		}
	}
	// The session's own mode was never changed by a phase's narrowing.
	if m, ok := f.s.modes.Get(f.sess.ID); ok && m == core.PermPlan {
		t.Fatal("the session was left in plan mode")
	}
	// One conversation: every phase shares the session transcript.
	reqs := script.Requests()
	last := reqs[len(reqs)-1]
	if n := len(last.Messages); n < 18 {
		t.Fatalf("last request has %d messages; phases do not share the conversation", n)
	}
}

// S2: verify false twice on goal 2; goal 1 is never re-entered.
func TestGoalFlowVerifyRetries(t *testing.T) {
	script := model.NewScript(
		implemented("g1"), verified(true),
		implemented("g2a"), verified(false),
		implemented("g2b"), verified(false),
		implemented("g2c"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	run, err := f.s.Workflows().Start(context.Background(), f.sess.ID, goalflow.Name, "two goals", workflow.StartOptions{Goals: []string{"first", "second"}})
	if err != nil {
		t.Fatal(err)
	}
	c := f.context(t, f.wait(t, run.ID, core.WorkflowCompleted))
	if c.Goals.Goals[0].Attempts != 1 || c.Goals.Goals[1].Attempts != 3 {
		t.Fatalf("attempts %d %d", c.Goals.Goals[0].Attempts, c.Goals.Goals[1].Attempts)
	}
	if c.Goals.Goals[1].ImplementationSummary != "g2c" {
		t.Fatalf("summary %q", c.Goals.Goals[1].ImplementationSummary)
	}
	for _, r := range c.Goals.Receipts {
		if r.Operation == "verify" && r.GoalID == c.Goals.Goals[0].ID && r.Revision > 2 {
			t.Fatal("goal 1 verified again")
		}
	}
}

// S3: append_goal and insert_goal(0, …) mid-implement keep ids and the
// active goal; the new goals run in list order.
func TestGoalFlowMidRunMutations(t *testing.T) {
	script := model.NewScript(
		step("implement_goal", tc("append_goal", map[string]any{"goal": "appended"}), tc("insert_goal", map[string]any{"index": 0, "goal": "inserted"})),
		implemented("first"), verified(true),
		implemented("inserted"), verified(true),
		implemented("second"), verified(true),
		implemented("appended"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	run, err := f.s.Workflows().Start(context.Background(), f.sess.ID, goalflow.Name, "grow the list", workflow.StartOptions{Goals: []string{"first", "second"}})
	if err != nil {
		t.Fatal(err)
	}
	start := f.context(t, run)
	firstID := start.Goals.Goals[0].ID
	c := f.context(t, f.wait(t, run.ID, core.WorkflowCompleted))
	var texts, sums []string
	for _, g := range c.Goals.Goals {
		texts = append(texts, g.Text)
		sums = append(sums, g.ImplementationSummary)
		if g.Status != goalflow.GoalVerified {
			t.Fatalf("goal %+v", g)
		}
	}
	if strings.Join(texts, ",") != "inserted,first,second,appended" || strings.Join(sums, ",") != "inserted,first,second,appended" {
		t.Fatalf("order %v summaries %v", texts, sums)
	}
	if c.Goals.Goals[1].ID != firstID {
		t.Fatal("ids changed")
	}
	for _, r := range c.Goals.Receipts {
		if (r.Operation == "append" || r.Operation == "insert") && r.ActiveGoalID != firstID {
			t.Fatalf("a mutation moved the active goal: %+v", r)
		}
	}
	// The mutation tools answered in the same task, which then went on.
	if done, _ := f.s.Workflows().Get(run.ID); len(done.PhaseTasks) != 9 {
		t.Fatalf("%d phase tasks", len(done.PhaseTasks))
	}
}

// answer waits for the run's pending give-up question and answers it.
func (f *flowServer) answer(t *testing.T, runID, answer string) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		r, _ := f.s.Workflows().Get(runID)
		if n := len(r.PhaseTasks); n > 0 {
			aprs, _ := f.st.ListApprovals(ctx, r.PhaseTasks[n-1], string(core.ApprovalPending))
			for _, a := range aprs {
				if a.Kind == core.ApprovalKindQuestion && len(a.Questions) == 1 && a.Questions[0].Header == "Goal-max" {
					if err := f.st.AnswerApproval(ctx, a.ID, map[string]string{a.Questions[0].Question: answer}, "test", core.Now()); err != nil {
						t.Fatal(err)
					}
					return
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no give-up question was asked")
}

// S5: a text-only model. Five idle attempts bring the give-up question;
// Keep trying gives a fresh budget; Stop fails the run (resumable); Resume
// starts the phase again, and a model that finally calls the tool finishes.
func TestGoalFlowTextOnlyGiveUp(t *testing.T) {
	var steps []model.ScriptStep
	for i := 0; i < 2*goalflow.MaxAttempts; i++ {
		steps = append(steps, model.ScriptStep{Phase: "clarify", Text: "done"})
	}
	steps = append(steps,
		step("clarify", tc("complete_clarification", map[string]any{"notes": "none needed"})),
		step("decide_goals", tc("finalize_goals", map[string]any{"goals": []string{"one"}})),
		implemented("a"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "ok", "files": []string{}})))
	f := newFlowServer(t, model.NewScript(steps...), true)
	run, err := f.s.Workflows().Start(context.Background(), f.sess.ID, goalflow.Name, "something", workflow.StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	f.answer(t, run.ID, goalflow.GiveUpKeep)
	f.answer(t, run.ID, goalflow.GiveUpStop)
	failed := f.wait(t, run.ID, core.WorkflowFailed)
	if failed.Phase != "clarify" || failed.PauseReason != "gave_up" || len(failed.PhaseTasks) != 2*goalflow.MaxAttempts {
		t.Fatalf("%+v", failed)
	}
	c := f.context(t, failed)
	if !strings.Contains(c.FailReason, "clarify phase ended 5 times without calling complete_clarification()") {
		t.Fatalf("reason %q", c.FailReason)
	}
	task, _ := f.st.GetTask(context.Background(), failed.PhaseTasks[1])
	if !strings.Contains(task.Input, "retry 2 of 5") {
		t.Fatalf("retry input %q", task.Input)
	}
	if _, err := f.s.Workflows().Resume(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	f.wait(t, run.ID, core.WorkflowCompleted)
}

var goalIDPattern = regexp.MustCompile(`\[(gol_[a-z0-9]+)\]`)

// goalIDs are the goal ids of the newest goal list a request shows.
func goalIDs(req model.Request) []string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if m := goalIDPattern.FindAllStringSubmatch(req.Messages[i].Content, -1); len(m) > 0 {
			var out []string
			for _, x := range m {
				out = append(out, x[1])
			}
			return out
		}
	}
	return nil
}

// S4 in a real run: the model postpones the second goal (applied at once)
// and skips the active one (the turn ends, applied once); then the third
// goal runs, and the postponed one last.
func TestGoalFlowControlsRun(t *testing.T) {
	script := model.NewScript(
		model.ScriptStep{Phase: "implement_goal", Calls: func(req model.Request) []model.ToolCall {
			ids := goalIDs(req)
			return []model.ToolCall{
				tc("postpone_goal", map[string]any{"goal_id": ids[1], "reason": "needs the third first"}),
				tc("skip_goal", map[string]any{"goal_id": ids[0], "reason": "already done upstream"}),
				tc("bash", map[string]any{"command": "echo never"}),
			}
		}},
		implemented("third"), verified(true),
		implemented("second"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "one skipped", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	run, err := f.s.Workflows().Start(context.Background(), f.sess.ID, goalflow.Name, "three goals", workflow.StartOptions{Goals: []string{"first", "second", "third"}})
	if err != nil {
		t.Fatal(err)
	}
	done := f.wait(t, run.ID, core.WorkflowCompleted)
	c := f.context(t, done)
	st := map[string]goalflow.GoalStatus{}
	for _, g := range c.Goals.Goals {
		st[g.Text] = g.Status
	}
	if st["first"] != goalflow.GoalSkipped || st["second"] != goalflow.GoalVerified || st["third"] != goalflow.GoalVerified {
		t.Fatalf("statuses %v", st)
	}
	if c.Goals.Goals[1].ImplementationSummary != "second" || c.Goals.Goals[2].ImplementationSummary != "third" {
		t.Fatal("order wrong")
	}
	var ops []string
	for _, r := range c.Goals.Receipts {
		ops = append(ops, r.Operation)
	}
	if got := strings.Join(ops, ","); !strings.Contains(got, "postpone,skip_requested,skip,") {
		t.Fatalf("receipts %s", got)
	}
	// The skip ended the turn: the bash call after it was not run.
	if done.PhaseTasks == nil || len(done.PhaseTasks) != 6 {
		t.Fatalf("%d phase tasks", len(done.PhaseTasks))
	}
}

// S9: the daemon stops mid-implement and a new one starts on the same file
// store: the run resumes unattended, with no attempt counted for the stop.
func TestGoalFlowDaemonRestart(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "state.json")
	first := model.NewScript(model.ScriptStep{Phase: "implement_goal", Block: true})
	a := newFlowServerAt(t, first, true, home, state)
	run, err := a.s.Workflows().Start(context.Background(), a.sess.ID, goalflow.Name, "one goal", workflow.StartOptions{Goals: []string{"only"}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(first.Requests()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the phase never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := a.s.Close(); err != nil {
		t.Fatal(err)
	}
	second := model.NewScript(implemented("only"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "ok", "files": []string{}})))
	b := newFlowServerAt(t, second, true, home, state)
	done := b.wait(t, run.ID, core.WorkflowCompleted)
	if len(done.PhaseTasks) != 4 {
		t.Fatalf("phase tasks %v", done.PhaseTasks)
	}
	c := b.context(t, done)
	if c.Goals.Goals[0].Attempts != 1 {
		t.Fatalf("attempts %d", c.Goals.Goals[0].Attempts)
	}
	first4, _ := b.st.GetTask(context.Background(), done.PhaseTasks[0])
	if first4.State == core.TaskCompleted {
		t.Fatal("the interrupted phase task claims completion")
	}
}

// S14: with no workflow run, a prompt's tool list and system prompt are
// the same whether goal-flow is on or off.
func TestGoalFlowNoRunLeavesPromptsUnchanged(t *testing.T) {
	run := func(on bool) model.Request {
		p := model.NewScript(model.ScriptStep{Text: "hi"})
		f := newFlowServer(t, p, on)
		ws := filepath.Join(f.dir, "ws")
		_ = os.MkdirAll(ws, 0o755)
		id, err := f.s.executor.startMessageTurn(context.Background(), &recipient{agentID: "agt_g", Recipient: runtime.Recipient{Name: "goal", SessionID: f.sess.ID}}, "hello", "test")
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			task, _ := f.st.GetTask(context.Background(), id)
			if task.State.Terminal() {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("task did not finish")
			}
			time.Sleep(10 * time.Millisecond)
		}
		r := p.Requests()[0]
		r.System = strings.ReplaceAll(r.System, f.dir, "<home>")
		return r
	}
	off, on := run(false), run(true)
	if !reflect.DeepEqual(off.Tools, on.Tools) {
		t.Fatal("tool lists differ")
	}
	if off.System != on.System {
		t.Fatalf("system prompts differ")
	}
}

// TestGoalFlowPhasePreservesExplicitExecutionLimits: a phase task runs with
// the agent's explicit execution limits; the workflow never imposes or
// overrides a phase turn cap.
func TestGoalFlowPhasePreservesExplicitExecutionLimits(t *testing.T) {
	script := model.NewScript(
		implemented("one"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{}})),
	)
	f := newFlowServer(t, script, true)
	ctx := context.Background()
	ag, err := f.st.GetAgent(ctx, "agt_g")
	if err != nil {
		t.Fatal(err)
	}
	want := core.ExecutionConfig{
		Mode: core.ModeAutonomous, MaxRuntimeSec: 321, MaxBudgetUSD: 7.5,
		MaxTokens: 123456, MaxTurns: 42, MaxToolOutput: 64 * 1024,
		ApprovalPolicy: core.ApprovalSensitive,
	}
	ag.Execution = want
	if err := f.st.UpdateAgent(ctx, ag, ag.Version); err != nil {
		t.Fatal(err)
	}
	run, err := f.s.Workflows().Start(ctx, f.sess.ID, goalflow.Name, "one goal", workflow.StartOptions{Goals: []string{"one"}})
	if err != nil {
		t.Fatal(err)
	}
	done := f.wait(t, run.ID, core.WorkflowCompleted)
	for i, id := range done.PhaseTasks {
		task, err := f.st.GetTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(task.Execution, want) {
			t.Fatalf("phase task %d execution = %+v, want %+v", i, task.Execution, want)
		}
	}
}

// A phase runs with the person's flags, also when a program of the agent sent
// something to the conversation after them.
func TestGoalFlowKeepsThePersonsFlags(t *testing.T) {
	f := newFlowServer(t, model.NewScript(implemented("one"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{}}))), true)
	ctx := context.Background()
	now := core.Now().Add(-time.Minute)
	turn := func(id string, mode core.PermissionMode, meta map[string]string) {
		now = now.Add(time.Second)
		x := core.DefaultExecutionConfig()
		x.PermissionMode = mode
		if err := f.st.CreateTask(ctx, &core.Task{ID: id, AgentID: "agt_g", SessionID: f.sess.ID, State: core.TaskCompleted, Input: "x", Execution: x, Metadata: meta, CreatedAt: now, Version: 1}); err != nil {
			t.Fatal(err)
		}
	}
	turn("tsk_1", core.PermManual, map[string]string{"disallowed_tools": "Bash(rm *)", InteractiveKey: "true"})
	turn("tsk_2", core.PermAuto, map[string]string{"allowed_tools": "Bash", "mcp_config": "{}", core.MetaFromProgram: "true"})
	run, err := f.s.Workflows().Start(ctx, f.sess.ID, goalflow.Name, "one goal", workflow.StartOptions{Goals: []string{"one"}})
	if err != nil {
		t.Fatal(err)
	}
	phases := f.wait(t, run.ID, core.WorkflowCompleted).PhaseTasks
	if len(phases) != 3 {
		t.Fatalf("phases %v", phases)
	}
	for _, id := range phases {
		task, err := f.st.GetTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if m := task.Metadata; m["disallowed_tools"] != "Bash(rm *)" || m["allowed_tools"]+m["mcp_config"] != "" || task.Execution.PermissionMode != core.PermManual {
			t.Fatalf("%s %v", task.Execution.PermissionMode, m)
		}
	}
}

// A start in an older conversation brings flags of its own: they count, and not
// those of the turn before it, until the person sends a prompt.
func TestGoalFlowRunsWithTheFlagsOfItsStart(t *testing.T) {
	f := newFlowServer(t, model.NewScript(), true)
	ctx := context.Background()
	prompt := func(id string, at time.Time, meta map[string]string) {
		if err := f.st.CreateTask(ctx, &core.Task{ID: id, AgentID: "agt_g", SessionID: f.sess.ID, State: core.TaskCompleted, Input: "x", Execution: core.DefaultExecutionConfig(), Metadata: meta, CreatedAt: at, Version: 1}); err != nil {
			t.Fatal(err)
		}
	}
	prompt("tsk_1", core.Now().Add(-time.Minute), map[string]string{"allowed_tools": "Bash", InteractiveKey: "true"})
	run, err := f.s.Workflows().Start(ctx, f.sess.ID, goalflow.Name, "one goal", workflow.StartOptions{Goals: []string{"one"},
		Settings: map[string]string{ProjectDirKey: "", "disallowed_tools": "Bash(rm *)", "tools": "Read", runtime.RestrictedKey: "true"}})
	if err != nil {
		t.Fatal(err)
	}
	phase := func(id string) map[string]string {
		t.Helper()
		if err := (workflowHost{f.s}).SubmitTask(ctx, f.sess.ID, id, workflow.PhaseSpec{Input: "go"}, map[string]string{core.MetaWorkflowRunID: run.ID}); err != nil {
			t.Fatal(err)
		}
		task, err := f.st.GetTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return task.Metadata
	}
	if m := phase("tsk_phase1"); m["disallowed_tools"] != "Bash(rm *)" || m["tools"] != "Read" || m[runtime.RestrictedKey] != "true" || m["allowed_tools"] != "" {
		t.Errorf("not the flags of the start: %v", m)
	}
	prompt("tsk_2", core.Now().Add(time.Second), map[string]string{"tools": "Bash", InteractiveKey: "true"})
	if m := phase("tsk_phase2"); m["tools"] != "Bash" || m["disallowed_tools"] != "" {
		t.Errorf("not the flags of the prompt after it: %v", m)
	}
}

// TestGoalFlowPhaseAllowsMoreThan25Turns: with no configured turn cap a phase
// may run past the old fixed 25-turn limit and still complete.
func TestGoalFlowPhaseAllowsMoreThan25Turns(t *testing.T) {
	steps := make([]model.ScriptStep, 0, 34)
	for i := 0; i < 30; i++ {
		steps = append(steps, step("implement_goal", tc("list_goals", map[string]any{})))
	}
	steps = append(steps,
		implemented("long"),
		verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "long done", "files": []string{}})),
	)
	script := model.NewScript(steps...)
	f := newFlowServer(t, script, true)
	ctx := context.Background()
	run, err := f.s.Workflows().Start(ctx, f.sess.ID, goalflow.Name, "a long phase", workflow.StartOptions{Goals: []string{"long"}})
	if err != nil {
		t.Fatal(err)
	}
	done := f.wait(t, run.ID, core.WorkflowCompleted)
	turns := 0
	for _, p := range script.Phases() {
		if p == "implement_goal" {
			turns++
		}
	}
	if turns <= 25 {
		t.Fatalf("implement_goal ran %d turns; expected more than 25", turns)
	}
	c := f.context(t, done)
	if len(c.Goals.Goals) != 1 || c.Goals.Goals[0].Status != goalflow.GoalVerified {
		t.Fatalf("goal context %+v", c.Goals.Goals)
	}
}
