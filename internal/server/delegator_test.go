package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// childTaskOf finds the single task assigned to the given agent.
func childTaskOf(t *testing.T, srv *Server, agentID string) *core.Task {
	t.Helper()
	tasks, err := srv.Store.ListTasks(context.Background(), store.TaskFilter{AgentID: agentID})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 {
		t.Fatalf("tasks for %s = %d, want 1", agentID, len(tasks))
	}
	return tasks[0]
}

// spawnCount counts agents labelled delegated=true.
func spawnCount(t *testing.T, srv *Server) int {
	t.Helper()
	agents, err := srv.Store.ListAgents(context.Background(),
		store.AgentFilter{Label: map[string]string{"delegated": "true"}})
	if err != nil {
		t.Fatal(err)
	}
	return len(agents)
}

// These tests drive delegator.Delegate directly rather than through the task
// tool inside a parent run: the executor's single runtime engine is
// non-reentrant (runSerial), so a synchronous delegation from inside a running
// turn cannot complete (see the delegation deadlock noted in the changelog
// work). Delegate is exactly what the runtime's task tool calls.

func TestDelegatorSpawnsScopedChild(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "child done"}})
	parent, task := seedAgentAndTask(t, srv, "delegate please")

	d := &delegator{exec: exec, parent: task, depth: 0}
	answer, err := d.Delegate(context.Background(), "helper", "do the thing")
	if err != nil {
		t.Fatalf("Delegate: %v", err)
	}
	if answer != "child done" {
		t.Fatalf("answer = %q, want the child's final text", answer)
	}

	// A child agent named "helper" was spawned from the parent, with halved
	// budgets (floored at safe minimums) and a delegated label.
	ctx := context.Background()
	agents, err := srv.Store.ListAgents(ctx, store.AgentFilter{Name: "helper"})
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 {
		t.Fatalf("agents named helper = %d, want 1", len(agents))
	}
	child := agents[0]
	if child.ID == parent.ID {
		t.Fatal("child agent reuses the parent's id")
	}
	if child.Labels["delegated"] != "true" {
		t.Fatalf("child labels = %v, want delegated=true", child.Labels)
	}
	if child.Labels["parent"] != parent.ID {
		t.Fatalf("child parent label = %q, want %q", child.Labels["parent"], parent.ID)
	}
	// A subagent carries no budget of its own: every limit is lifted so a
	// long research task is never cut off mid-turn (owner's rule).
	if !child.Execution.Unlimited {
		t.Fatal("child execution should be Unlimited")
	}
	if child.Execution.MaxRuntimeSec != 0 || child.Execution.MaxBudgetUSD != 0 ||
		child.Execution.MaxTokens != 0 || child.Execution.MaxTurns != 0 {
		t.Fatalf("child limits should all be 0 (unlimited): %+v", child.Execution)
	}
	if child.Model != parent.Model || child.Provider != parent.Provider {
		t.Fatalf("child model/provider = %s/%s, want %s/%s",
			child.Model, child.Provider, parent.Model, parent.Provider)
	}

	// The child task is its own task, linked to the parent, and completed with
	// the child's answer.
	childTask := childTaskOf(t, srv, child.ID)
	if childTask.ParentTaskID != task.ID {
		t.Fatalf("child parent_task_id = %q, want %q", childTask.ParentTaskID, task.ID)
	}
	if childTask.State != core.TaskCompleted {
		t.Fatalf("child state = %s error=%q", childTask.State, childTask.Error)
	}
	if childTask.Result != "child done" {
		t.Fatalf("child result = %q", childTask.Result)
	}
	if childTask.Input != "do the thing" {
		t.Fatalf("child input = %q", childTask.Input)
	}

	// The acceptance event records the delegation linkage.
	events, err := srv.Store.ListEvents(ctx, childTask.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var accepted map[string]any
	for _, ev := range events {
		if ev.Type == "task.accepted" {
			accepted = ev.Data
		}
	}
	if accepted == nil {
		t.Fatalf("no task.accepted event for child: %+v", events)
	}
	if accepted["delegated"] != true {
		t.Fatalf("accepted event delegated = %v", accepted["delegated"])
	}
	if accepted["parent_task_id"] != task.ID {
		t.Fatalf("accepted event parent_task_id = %v", accepted["parent_task_id"])
	}
}

func TestDelegatorReusesExistingAgent(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "child done"}})
	_, task := seedAgentAndTask(t, srv, "delegate please")

	// A pre-existing agent the parent addresses by id: it must be reused, not
	// duplicated.
	now := core.Now()
	helper := &core.Agent{
		ID:        "agt_helper",
		Name:      "helper",
		Model:     "fake-1",
		Provider:  "fake",
		Runtime:   core.RuntimeFreehand,
		Execution: core.DefaultExecutionConfig(),
		Sandbox:   core.SandboxConfig{Executor: "local"},
		Version:   1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := srv.Store.CreateAgent(context.Background(), helper); err != nil {
		t.Fatal(err)
	}

	d := &delegator{exec: exec, parent: task, depth: 0}
	answer, err := d.Delegate(context.Background(), "agt_helper", "do the thing")
	if err != nil {
		t.Fatalf("Delegate: %v", err)
	}
	if answer != "child done" {
		t.Fatalf("answer = %q", answer)
	}

	// The child task ran on the existing agent.
	childTask := childTaskOf(t, srv, "agt_helper")
	if childTask.ParentTaskID != task.ID {
		t.Fatalf("child parent_task_id = %q, want %q", childTask.ParentTaskID, task.ID)
	}
	if childTask.State != core.TaskCompleted {
		t.Fatalf("child state = %s error=%q", childTask.State, childTask.Error)
	}

	// No scoped subagent was spawned for this delegation.
	if n := spawnCount(t, srv); n != 0 {
		t.Fatalf("spawned %d agents for an existing ref, want 0", n)
	}
}

func TestDelegatorDepthLimit(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	_, task := seedAgentAndTask(t, srv, "delegate please")

	d := &delegator{exec: exec, parent: task, depth: maxDelegationDepth}
	_, err := d.Delegate(context.Background(), "helper", "x")
	if err == nil || !strings.Contains(err.Error(), "depth limit") {
		t.Fatalf("err = %v, want delegation depth limit error", err)
	}

	// Nothing was spawned: the limit is checked before any resolution.
	if n := spawnCount(t, srv); n != 0 {
		t.Fatalf("spawned %d agents despite the depth limit, want 0", n)
	}
}

func TestDelegatorCancelledContext(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	_, task := seedAgentAndTask(t, srv, "delegate please")

	d := &delegator{exec: exec, parent: task, depth: 0}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := d.Delegate(ctx, "helper", "x")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if n := spawnCount(t, srv); n != 0 {
		t.Fatalf("spawned %d agents despite a cancelled context, want 0", n)
	}
}

// A subagent that is still being made when its parent is stopped does not go
// on alone; one of a person at the prompt does (card #411).
func TestDelegatorParentStoppedMeanwhile(t *testing.T) {
	for _, interactive := range []string{"", "true"} {
		srv, exec := executorHarness(t, []model.FakeTurn{{Text: "child done"}})
		_, task := seedAgentAndTask(t, srv, "delegate please")
		task.Metadata = map[string]string{InteractiveKey: interactive}
		d := exec.delegatorFor(task, 0)
		if err := exec.transition(context.Background(), task, core.TaskCancelled); err != nil {
			t.Fatal(err)
		}
		answer, err := d.Delegate(context.Background(), "helper", "x")
		if went := err == nil && answer == "child done"; went != (interactive == "true") {
			t.Errorf("interactive %q: %q %v", interactive, answer, err)
		}
	}
}

// slowProvider takes a fixed time per completion so a test can tell concurrent
// delegations from serialized ones without depending on machine speed.
type slowProvider struct {
	delay time.Duration
	// inFlight and peak count concurrent Complete calls.
	inFlight, peak atomic.Int32
	// gate, when set, holds each call until that many are in flight (or
	// delay passes), so overlap is observed without timing assumptions.
	gate int32
}

func (p *slowProvider) Name() string { return "slow" }

func (p *slowProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	if req.Judge {
		return model.JudgeAllows()
	}
	n := p.inFlight.Add(1)
	defer p.inFlight.Add(-1)
	for {
		old := p.peak.Load()
		if n <= old || p.peak.CompareAndSwap(old, n) {
			break
		}
	}
	done := &model.Response{
		Message:    model.Message{Role: model.RoleAssistant, Content: "child done"},
		StopReason: "end_turn",
	}
	limit := time.After(p.delay)
	// Gated: answer as soon as gate calls overlapped; otherwise after delay.
	for p.gate == 0 || p.peak.Load() < p.gate {
		select {
		case <-limit:
			return done, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	return done, nil
}

// TestDelegatorConcurrentChildrenRunInParallel proves that N concurrent
// Delegate calls each get their own run and do not serialize behind a shared
// lock: the provider holds every call until all five are in flight at once
// (or 10s pass), and the peak concurrency must be five. It used to bound the
// wall time (1.2s against a 2s serial floor), which flaked on loaded runners.
func TestDelegatorConcurrentChildrenRunInParallel(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	const perTurn = 10 * time.Second // only reached if the calls serialize
	const children = 5
	prov := &slowProvider{delay: perTurn, gate: children}
	srv.Provider = prov
	_, task := seedAgentAndTask(t, srv, "delegate please")

	start := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, children)
	for i := 0; i < children; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			d := &delegator{exec: exec, parent: task, depth: 0}
			answer, err := d.Delegate(context.Background(), fmt.Sprintf("helper-%d", i), "work")
			if err != nil {
				errs <- err
				return
			}
			if answer != "child done" {
				errs <- fmt.Errorf("child %d answer = %q", i, answer)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("delegate: %v", err)
	}
	if peak := prov.peak.Load(); peak != children {
		t.Fatalf("at most %d of %d children's model calls ran at once; they are serializing", peak, children)
	}
	t.Logf("%d concurrent children finished in %v", children, time.Since(start))

	// Each delegation spawned its own scoped child and left it linked to the
	// parent, so parallelism did not collapse the children into one agent.
	for i := 0; i < children; i++ {
		agents, err := srv.Store.ListAgents(context.Background(),
			store.AgentFilter{Name: fmt.Sprintf("helper-%d", i)})
		if err != nil {
			t.Fatal(err)
		}
		if len(agents) != 1 {
			t.Fatalf("agents named helper-%d = %d, want 1", i, len(agents))
		}
		childTask := childTaskOf(t, srv, agents[0].ID)
		if childTask.ParentTaskID != task.ID {
			t.Fatalf("child %d parent_task_id = %q, want %q", i, childTask.ParentTaskID, task.ID)
		}
		if childTask.State != core.TaskCompleted {
			t.Fatalf("child %d state = %s error=%q", i, childTask.State, childTask.Error)
		}
	}
}

// TestDelegatorChildFailureIsSurfaced proves a FAILED child is reported to the
// parent as an error carrying the child's error text, not as an empty success.
func TestDelegatorChildFailureIsSurfaced(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Err: errors.New("provider exploded")}})
	_, task := seedAgentAndTask(t, srv, "delegate please")

	d := &delegator{exec: exec, parent: task, depth: 0}
	answer, err := d.Delegate(context.Background(), "helper", "doomed")
	if err == nil {
		t.Fatalf("Delegate returned nil error with answer %q, want the child's failure", answer)
	}
	if answer != "" {
		t.Fatalf("answer = %q, want empty on failure", answer)
	}
	if !strings.Contains(err.Error(), "provider exploded") {
		t.Fatalf("err = %v, want it to mention the child's error text", err)
	}

	// The child task itself is persisted as FAILED with the same error.
	agents, lerr := srv.Store.ListAgents(context.Background(), store.AgentFilter{Name: "helper"})
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(agents) != 1 {
		t.Fatalf("agents named helper = %d, want 1", len(agents))
	}
	childTask := childTaskOf(t, srv, agents[0].ID)
	if childTask.State != core.TaskFailed {
		t.Fatalf("child state = %s, want FAILED", childTask.State)
	}
	if !strings.Contains(childTask.Error, "provider exploded") {
		t.Fatalf("child error = %q, want it to contain the provider failure", childTask.Error)
	}
}

// TestDelegatorDepthChainAndCap builds a genuine parent->child->grandchild
// chain: each delegation's child task becomes the parent of the next, so the
// depths and ParentTaskID links form a real nesting. Three levels complete; a
// delegator at the cap (and beyond it) refuses before any resolution or spawn.
func TestDelegatorDepthChainAndCap(t *testing.T) {
	if maxDelegationDepth != 3 {
		t.Fatalf("%d levels, Claude Code allows 3", maxDelegationDepth)
	}
	srv, exec := executorHarness(t, []model.FakeTurn{
		{Text: "chain done"}, {Text: "chain done"}, {Text: "chain done"},
	})
	_, task := seedAgentAndTask(t, srv, "root")

	parent := task
	for depth := 0; depth < 3; depth++ {
		d := &delegator{exec: exec, parent: parent, depth: depth}
		answer, err := d.Delegate(context.Background(), fmt.Sprintf("chain-%d", depth), "x")
		if err != nil {
			t.Fatalf("depth %d Delegate: %v", depth, err)
		}
		if answer != "chain done" {
			t.Fatalf("depth %d answer = %q", depth, answer)
		}
		agents, err := srv.Store.ListAgents(context.Background(),
			store.AgentFilter{Name: fmt.Sprintf("chain-%d", depth)})
		if err != nil {
			t.Fatal(err)
		}
		if len(agents) != 1 {
			t.Fatalf("agents named chain-%d = %d, want 1", depth, len(agents))
		}
		child := childTaskOf(t, srv, agents[0].ID)
		if child.ParentTaskID != parent.ID {
			t.Fatalf("depth %d child parent_task_id = %q, want %q", depth, child.ParentTaskID, parent.ID)
		}
		if child.State != core.TaskCompleted {
			t.Fatalf("depth %d child state = %s error=%q", depth, child.State, child.Error)
		}
		parent = child
	}
	if n := spawnCount(t, srv); n != 3 {
		t.Fatalf("spawned %d agents over a depth-3 chain, want 3", n)
	}

	// At the cap and beyond it, Delegate refuses without resolving or spawning.
	for _, depth := range []int{maxDelegationDepth, 5} {
		before := spawnCount(t, srv)
		d := &delegator{exec: exec, parent: parent, depth: depth}
		if _, err := d.Delegate(context.Background(), "too-deep", "x"); err == nil ||
			!strings.Contains(err.Error(), "depth limit") {
			t.Fatalf("depth-%d Delegate err = %v, want depth limit", depth, err)
		}
		if after := spawnCount(t, srv); after != before {
			t.Fatalf("spawn count changed from %d to %d across a refused depth-%d delegation",
				before, after, depth)
		}
	}
}

// TestDelegatorChildTaskDiscoverableByParent asserts a spawned child task is
// persisted with ParentTaskID and can be found through the store's task
// listing. TaskFilter has no ParentTaskID field, so the filter is applied here
// over the (small) unfiltered list rather than widening the store interface.
func TestDelegatorChildTaskDiscoverableByParent(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "child done"}})
	_, task := seedAgentAndTask(t, srv, "delegate please")

	d := &delegator{exec: exec, parent: task, depth: 0}
	if _, err := d.Delegate(context.Background(), "helper", "subtask"); err != nil {
		t.Fatalf("Delegate: %v", err)
	}

	all, err := srv.Store.ListTasks(context.Background(), store.TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var children []*core.Task
	for _, tk := range all {
		if tk.ParentTaskID == task.ID {
			children = append(children, tk)
		}
	}
	if len(children) != 1 {
		t.Fatalf("tasks with parent_task_id=%s = %d, want 1", task.ID, len(children))
	}
	child := children[0]
	if child.ID == task.ID {
		t.Fatal("child is the parent task")
	}
	if child.State != core.TaskCompleted || child.Result != "child done" {
		t.Fatalf("child state=%s result=%q", child.State, child.Result)
	}
}

// parentEvents returns the parent task's events of the given type.
func parentEvents(t *testing.T, srv *Server, taskID, typ string) []*core.Event {
	t.Helper()
	all, err := srv.Store.ListEvents(context.Background(), taskID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []*core.Event
	for _, ev := range all {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

// TestDelegatorAnnouncesLifecycleOnParent checks the subagent.started and
// subagent.finished events clients use to render the agent panel, and the
// description/background labels carried on the child task.
func TestDelegatorAnnouncesLifecycleOnParent(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "child done"}})
	_, task := seedAgentAndTask(t, srv, "delegate please")

	d := &delegator{exec: exec, parent: task, depth: 0}
	ctx := runtime.WithDelegationOptions(context.Background(),
		runtime.DelegationOptions{Description: "Survey the code", Background: true})
	if _, err := d.Delegate(ctx, "helper", "look around"); err != nil {
		t.Fatalf("Delegate: %v", err)
	}

	started := parentEvents(t, srv, task.ID, "subagent.started")
	finished := parentEvents(t, srv, task.ID, "subagent.finished")
	if len(started) != 1 || len(finished) != 1 {
		t.Fatalf("started=%d finished=%d, want 1 each", len(started), len(finished))
	}
	s := started[0].Data
	if s["agent_name"] != "helper" || s["description"] != "Survey the code" || s["background"] != true {
		t.Fatalf("started data = %v", s)
	}
	childID, _ := s["child_task_id"].(string)
	if childID == "" || finished[0].Data["child_task_id"] != childID {
		t.Fatalf("child ids differ: started=%v finished=%v", s, finished[0].Data)
	}
	if finished[0].Data["state"] != string(core.TaskCompleted) {
		t.Fatalf("finished state = %v", finished[0].Data["state"])
	}
	if _, ok := finished[0].Data["elapsed_ms"]; !ok {
		t.Fatal("finished event lacks elapsed_ms")
	}
	if started[0].Seq >= finished[0].Seq {
		t.Fatal("started must precede finished")
	}

	child, err := srv.Store.GetTask(context.Background(), childID)
	if err != nil {
		t.Fatal(err)
	}
	if child.Metadata["description"] != "Survey the code" || child.Metadata["background"] != "true" || child.Metadata[runtime.UnattendedKey] != "true" {
		t.Fatalf("child metadata = %v", child.Metadata)
	}
}

// TestDelegatorAnnouncesFailure reports a failed child's state and error.
func TestDelegatorAnnouncesFailure(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Err: errors.New("provider exploded")}})
	_, task := seedAgentAndTask(t, srv, "delegate please")

	d := &delegator{exec: exec, parent: task, depth: 0}
	if _, err := d.Delegate(context.Background(), "helper", "doomed"); err == nil {
		t.Fatal("want failure")
	}
	finished := parentEvents(t, srv, task.ID, "subagent.finished")
	if len(finished) != 1 {
		t.Fatalf("finished events = %d", len(finished))
	}
	if finished[0].Data["state"] != string(core.TaskFailed) {
		t.Fatalf("state = %v", finished[0].Data["state"])
	}
	if msg, _ := finished[0].Data["error"].(string); !strings.Contains(msg, "provider exploded") {
		t.Fatalf("error = %q", msg)
	}
}

func TestChildProgressCountsToolCalls(t *testing.T) {
	t.Parallel()
	p := &childProgress{}
	if _, ok := p.observe(core.Event{Type: "context.usage", Data: map[string]any{"tokens": 900}}); ok {
		t.Fatal("usage event announced")
	}
	f, ok := p.observe(core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "command": "ls"}})
	if !ok || f["tool_uses"] != 1 || f["tool"] != "bash" || f["command"] != "ls" || f["tokens"] != int64(900) {
		t.Fatalf("progress %v %v", f, ok)
	}
	p.observe(core.Event{Type: "tool.start", Data: map[string]any{"tool": "read_file"}})
	p.observe(core.Event{Type: "task.completed", Data: map[string]any{"used_tokens": int64(4200)}})
	if tot := p.totals(); tot["tool_uses"] != 2 || tot["tokens"] != int64(4200) {
		t.Fatalf("totals %v", tot)
	}
}

// A child of an interactive conversation (and its children) is marked so
// its permission prompts reach the person; a child of an API task is not,
// and only a marked child gets a permission asker.
func TestDelegatorChildPromptsUser(t *testing.T) {
	for _, interactive := range []bool{true, false} {
		srv, exec := executorHarness(t, []model.FakeTurn{{Text: "child done"}})
		_, task := seedAgentAndTask(t, srv, "delegate please")
		if interactive {
			task.Metadata = map[string]string{InteractiveKey: "true"}
		}
		d := &delegator{exec: exec, parent: task, depth: 0}
		if _, err := d.Delegate(context.Background(), "helper", "look around"); err != nil {
			t.Fatalf("Delegate: %v", err)
		}
		started := parentEvents(t, srv, task.ID, "subagent.started")
		childID, _ := started[0].Data["child_task_id"].(string)
		child, err := srv.Store.GetTask(context.Background(), childID)
		if err != nil {
			t.Fatal(err)
		}
		if got := child.Metadata[PromptUserKey] == "true"; got != interactive {
			t.Fatalf("interactive=%v: child metadata %v", interactive, child.Metadata)
		}
		if got := exec.permissionAsk(child, nil, 1) != nil; got != interactive {
			t.Fatalf("interactive=%v: permission asker %v", interactive, got)
		}
		if exec.askUser(child, nil, 1) != nil {
			t.Fatal("a child must not get ask_user_question")
		}
	}
}

// A task from the onlybash client (no_approval_queue) and its children get
// no approval gate, so nothing waits on a queue nobody decides; an API task
// keeps its gate.
func TestNoApprovalQueue(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "child done"}})
	_, task := seedAgentAndTask(t, srv, "delegate please")
	task.Execution.ApprovalPolicy = core.ApprovalSensitive
	if exec.approvalGate(task) == nil {
		t.Fatal("an API task lost its approval gate")
	}
	task.Metadata = map[string]string{NoApprovalQueueKey: "true"}
	if exec.approvalGate(task) != nil {
		t.Fatal("a client task still gets an approval gate")
	}
	d := &delegator{exec: exec, parent: task, depth: 0}
	if _, err := d.Delegate(context.Background(), "helper", "look around"); err != nil {
		t.Fatalf("Delegate: %v", err)
	}
	childID, _ := parentEvents(t, srv, task.ID, "subagent.started")[0].Data["child_task_id"].(string)
	child, err := srv.Store.GetTask(context.Background(), childID)
	if err != nil {
		t.Fatal(err)
	}
	child.Execution.ApprovalPolicy = core.ApprovalSensitive
	if child.Metadata[NoApprovalQueueKey] != "true" || exec.approvalGate(child) != nil {
		t.Fatalf("child did not inherit no_approval_queue: %v", child.Metadata)
	}
}

// TestDelegatorSubagentSessionsReleaseTheirAgents is S35-6: ten subagent
// sessions create ten auto agents, each owned by its child session, and
// purging those sessions returns the agent count to what it was.
func TestDelegatorSubagentSessionsReleaseTheirAgents(t *testing.T) {
	script := make([]model.FakeTurn, 20)
	for i := range script {
		script[i] = model.FakeTurn{Text: "child done"}
	}
	srv, exec := executorHarness(t, script)
	_, task := seedAgentAndTask(t, srv, "delegate please")
	ctx := context.Background()
	before, err := srv.Store.ListAgents(ctx, store.AgentFilter{})
	if err != nil {
		t.Fatal(err)
	}

	const children = 10
	var wg sync.WaitGroup
	errs := make(chan error, children)
	for i := 0; i < children; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			d := &delegator{exec: exec, parent: task, depth: 0}
			if _, err := d.Delegate(ctx, fmt.Sprintf("helper-%d", i), "work"); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("delegate: %v", err)
	}

	agents, err := srv.Store.ListAgents(ctx, store.AgentFilter{Label: map[string]string{"auto_kind": "subagent"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != children {
		t.Fatalf("subagent agents = %d, want %d", len(agents), children)
	}
	for _, ag := range agents {
		if ag.Labels["auto"] != "true" {
			t.Fatalf("agent %s labels = %v, want auto=true", ag.ID, ag.Labels)
		}
		createdBy := ag.Labels["created_by"]
		if createdBy == "" {
			t.Fatalf("agent %s has no created_by", ag.ID)
		}
		sessions, err := srv.Store.ListSessions(ctx, store.SessionFilter{AgentID: ag.ID})
		if err != nil {
			t.Fatal(err)
		}
		if len(sessions) != 1 || sessions[0].ID != createdBy {
			var got []string
			for _, s := range sessions {
				got = append(got, s.ID)
			}
			t.Fatalf("agent %s owned by %q, sessions = %v", ag.ID, createdBy, got)
		}
	}

	// Purging each subagent's session removes its agent too.
	for _, ag := range agents {
		sessions, _ := srv.Store.ListSessions(ctx, store.SessionFilter{AgentID: ag.ID})
		if _, err := srv.Store.PurgeSession(ctx, sessions[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	after, err := srv.Store.ListAgents(ctx, store.AgentFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("agents after purging the subagent sessions = %d, want %d", len(after), len(before))
	}
}

// writeLocalSettings puts an untracked settings.local.json in a project.
func writeLocalSettings(t *testing.T, project, body string) {
	t.Helper()
	p := filepath.Join(project, ".onlybash", "settings.local.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const denyTouch = `{"permissions": {"deny": ["Bash(touch *)"]}}`

func touchTurns(name string) []model.FakeTurn {
	return []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"touch ` + name + `"}`}}},
		{Text: "done"},
	}
}

// ranTouch reports whether the session's touch command ran: its tool.end
// is not an error.
func ranTouch(t *testing.T, srv *Server, taskID string) bool {
	t.Helper()
	ends := parentEvents(t, srv, taskID, "tool.end")
	if len(ends) != 1 {
		t.Fatalf("tool.end events = %d, want 1", len(ends))
	}
	return ends[0].Data["is_error"] != true
}

// S58-9: a subagent in its own worktree obeys the deny rules of the
// project's untracked settings.local.json, which is not in the worktree.
func TestSubagentWorktreeObeysLocalSettings(t *testing.T) {
	srv, _, sp, _ := spawnHarness(t, touchTurns("made.txt"))
	repo := gitRepo(t)
	writeLocalSettings(t, repo, denyTouch)
	sp.task.Metadata[ProjectDirKey] = repo

	d := &delegator{exec: srv.executor, parent: sp.task}
	if _, err := d.Delegate(context.Background(), "helper", "touch it"); err != nil {
		t.Fatal(err)
	}
	agents, err := srv.Store.ListAgents(context.Background(), store.AgentFilter{Name: "helper"})
	if err != nil || len(agents) != 1 {
		t.Fatalf("agents: %v %v", agents, err)
	}
	child := childTaskOf(t, srv, agents[0].ID)
	if child.Metadata["worktree"] == "" {
		t.Fatal("the child has no worktree, so the test proves nothing")
	}
	if ranTouch(t, srv, child.ID) {
		t.Fatal("the subagent ran a command the project's settings.local.json denies")
	}
}

// A subagent that fails leaves its changes in its worktree, and the error says
// where they are.
func TestFailedSubagentKeepsItsChanges(t *testing.T) {
	srv, _, sp, _ := spawnHarness(t, []model.FakeTurn{touchTurns("made.txt")[0], {Err: errors.New("provider exploded")}})
	sp.task.Metadata[ProjectDirKey] = gitRepo(t)
	d := &delegator{exec: srv.executor, parent: sp.task}
	_, err := d.Delegate(context.Background(), "helper", "touch it")
	agents, lerr := srv.Store.ListAgents(context.Background(), store.AgentFilter{Name: "helper"})
	if err == nil || lerr != nil || len(agents) != 1 {
		t.Fatalf("%v, agents: %v %v", err, agents, lerr)
	}
	tree := childTaskOf(t, srv, agents[0].ID).Metadata["worktree"]
	if tree == "" || !strings.Contains(err.Error(), "provider exploded") || !strings.Contains(err.Error(), tree) {
		t.Errorf("the worktree is %q, the error: %v", tree, err)
	}
}

// The same holds for a spawned session in a worktree, for a turn a message
// starts there, and for a turn typed in it by a client that only knows its
// folder.
func TestSpawnedWorktreeObeysLocalSettings(t *testing.T) {
	script := append(touchTurns("one"), touchTurns("two")...)
	script = append(script, touchTurns("three")...)
	srv, _, sp, _ := spawnHarness(t, script)
	repo := gitRepo(t)
	writeLocalSettings(t, repo, denyTouch)
	sp.task.Metadata[ProjectDirKey] = repo
	ctx := context.Background()

	res, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "go", Isolation: "worktree", ToolCallID: "call_1"})
	if err != nil {
		t.Fatal(err)
	}
	first := waitTask(t, srv, res.TaskID)
	if ranTouch(t, srv, first.ID) {
		t.Fatal("the spawned session ran a denied command")
	}

	id, err := srv.executor.startMessageTurn(ctx, &recipient{Recipient: runtime.Recipient{SessionID: res.SessionID}, agentID: first.AgentID, last: first}, "more", "x")
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, id)
	if ranTouch(t, srv, id) {
		t.Fatal("a message-started turn ran a denied command")
	}

	typed := &core.Task{ID: "tsk_typed", AgentID: first.AgentID, SessionID: res.SessionID, State: core.TaskAccepted,
		Input: "typed", Execution: first.Execution, Metadata: map[string]string{ProjectDirKey: res.ProjectDir},
		CreatedAt: core.Now(), Version: 1}
	if err := srv.Store.CreateTask(ctx, typed); err != nil {
		t.Fatal(err)
	}
	if err := srv.executor.Run(ctx, typed.ID); err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, typed.ID)
	if ranTouch(t, srv, typed.ID) {
		t.Fatal("a turn typed in the worktree session ran a denied command")
	}
}

// An improvised name belongs to the parent agent that made it up: another
// parent using it gets its own subagent, not one with a different sandbox.
func TestDelegatorImprovisedNameIsPerParent(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "1"}, {Text: "2"}, {Text: "3"}, {Text: "4"}})
	ctx := context.Background()
	first, task := seedAgentAndTask(t, srv, "go")
	first.Sandbox.AllowHostFS = true
	if err := srv.Store.UpdateAgent(ctx, first, first.Version); err != nil {
		t.Fatal(err)
	}
	second := *first
	second.ID, second.Name, second.Version = "agt_second", "second", 1
	second.Sandbox = core.SandboxConfig{Executor: "local"}
	if err := srv.Store.CreateAgent(ctx, &second); err != nil {
		t.Fatal(err)
	}
	other := *task
	other.ID, other.AgentID, other.Version = "tsk_second", second.ID, 1
	if err := srv.Store.CreateTask(ctx, &other); err != nil {
		t.Fatal(err)
	}
	helper := func(parent *core.Task) *core.Agent {
		t.Helper()
		d := &delegator{exec: exec, parent: parent}
		if _, err := d.Delegate(ctx, "helper", "work"); err != nil {
			t.Fatal(err)
		}
		evs := parentEvents(t, srv, parent.ID, "subagent.started")
		id, _ := evs[len(evs)-1].Data["agent_id"].(string)
		ag, err := srv.Store.GetAgent(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return ag
	}
	a, b := helper(task), helper(&other)
	if a.ID == b.ID || b.Sandbox.AllowHostFS || b.Labels["parent"] != second.ID {
		t.Fatalf("second parent got %s (parent %s, host fs %v), the first parent's is %s", b.ID, b.Labels["parent"], b.Sandbox.AllowHostFS, a.ID)
	}
	if again := helper(task); again.ID != a.ID {
		t.Errorf("the same parent's name made a second agent %s, want %s", again.ID, a.ID)
	}
	// Tightening the parent's sandbox tightens the next subagent of that name.
	cur, err := srv.Store.GetAgent(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	cur.Sandbox.AllowHostFS = false
	if err := srv.Store.UpdateAgent(ctx, cur, cur.Version); err != nil {
		t.Fatal(err)
	}
	if c := helper(task); c.Sandbox.AllowHostFS {
		t.Error("the subagent kept the sandbox its parent no longer has")
	}
}
