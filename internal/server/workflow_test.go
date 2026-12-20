package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	if on {
		t.Setenv("ONLYBASH_EXPERIMENTAL_GOAL_FLOW", "1")
	} else {
		t.Setenv("ONLYBASH_EXPERIMENTAL_GOAL_FLOW", "")
	}
	st := store.NewMemory()
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "m1", DataDir: filepath.Join(home, "data"), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1"}
	s, err := New(context.Background(), cfg, Options{Version: "test", Provider: p, Store: st,
		Remote: remote.New(func() (map[string]config.RemoteHost, error) { return nil, nil }, "")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	now := core.Now()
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

// Text alone never moves a phase: five text-only attempts fail the run
// (resumably) still at clarify.
func TestGoalFlowTextNeverTransitions(t *testing.T) {
	var steps []model.ScriptStep
	for i := 0; i < goalflow.MaxAttempts; i++ {
		steps = append(steps, model.ScriptStep{Phase: "clarify", Text: "done"})
	}
	f := newFlowServer(t, model.NewScript(steps...), true)
	run, err := f.s.Workflows().Start(context.Background(), f.sess.ID, goalflow.Name, "something", workflow.StartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	failed := f.wait(t, run.ID, core.WorkflowFailed)
	if failed.Phase != "clarify" || failed.PauseReason != "gave_up" || len(failed.PhaseTasks) != goalflow.MaxAttempts {
		t.Fatalf("%+v", failed)
	}
	task, _ := f.st.GetTask(context.Background(), failed.PhaseTasks[1])
	if !strings.Contains(task.Input, "attempt 2 of 5") {
		t.Fatalf("retry input %q", task.Input)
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
