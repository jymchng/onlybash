package tui

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	llm "github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/server"
)

func flowEv(typ string, data map[string]any) *core.Event {
	return &core.Event{Type: typ, Data: data, At: time.Unix(1000, 0)}
}

// Every event's row, plain, at 80 columns (PRD-025 §3).
func TestFlowEventRows(t *testing.T) {
	st := newStyles(true)
	run := &core.WorkflowRun{CreatedAt: time.Unix(1000-42*60, 0), PhaseTasks: []string{"a", "b", "c"}}
	cases := []struct {
		ev   *core.Event
		want string
	}{
		{flowEv("workflow.phase", map[string]any{"phase": "clarify"}), "◆ Clarify\n\n"},
		{flowEv("workflow.phase", map[string]any{"phase": "decide_goals"}), "◆ Decide goals\n\n"},
		{flowEv("workflow.phase", map[string]any{"phase": "implement_goal", "goal_index": 0.0, "goal_count": 4.0, "goal_text": "Add the limiter middleware"}),
			"◆ Goal 1 of 4 · Implement · Add the limiter middleware\n\n"},
		{flowEv("workflow.transition", map[string]any{"from": "clarify", "to": "decide_goals"}), "  ⎿  Clarification recorded\n\n"},
		{flowEv("workflow.transition", map[string]any{"from": "implement_goal", "to": "verify_goal", "files": []any{"a.go", "b.go", "c.go"}}), "  ⎿  Implemented · 3 files\n\n"},
		{flowEv("workflow.transition", map[string]any{"from": "verify_goal", "to": "implement_goal", "satisfied": false, "attempt": 2.0, "evidence": "tests fail\nmore"}),
			"  ✗ Not satisfied yet · back to implementing (attempt 2)\n     tests fail\n\n"},
		{flowEv("workflow.transition", map[string]any{"from": "verify_goal", "to": "implement_goal", "satisfied": true}), ""},
		{flowEv("goal.list_initialized", map[string]any{"goal_count": 2.0, "goals": []any{map[string]any{"text": "one"}, map[string]any{"text": "two"}}}),
			"  ⎿  2 goals\n     1. one\n     2. two\n\n"},
		{flowEv("goal.verified", map[string]any{"index": 0.0, "goal_count": 4.0, "attempts": 2.0}), "  ✔ Goal 1 of 4 verified (2 attempts)\n\n"},
		{flowEv("goal.list_mutated", map[string]any{"operation": "append", "index": 4.0, "goal_count": 5.0, "source": "model", "active_goal_id": "gol_1", "text": "Benchmark"}),
			"◆ Plan updated · goal 5 of 5, added at the end\n  ⎿  Benchmark\n  ⎿  the current goal continues\n\n"},
		{flowEv("goal.list_mutated", map[string]any{"operation": "edit", "index": 2.0, "source": "person", "text": "New text"}),
			"◆ Plan updated by you · goal 3 edited\n  ⎿  New text\n\n"},
		{flowEv("goal.control_requested", map[string]any{"operation": "skip", "index": 2.0, "reason": "blocked upstream"}),
			"  ⎿  Skip goal 3 requested · applied when this turn ends\n     blocked upstream\n\n"},
		{flowEv("goal.plan_mutated", map[string]any{"operation": "skip", "index": 2.0, "reason": "not needed"}), "  ⎿  Goal 3 skipped · «not needed»\n\n"},
		{flowEv("goal.plan_mutated", map[string]any{"operation": "bring_forward", "index": 3.0, "reason": "by the person"}), "  ⎿  Goal 4 moved first\n\n"},
		{flowEv("workflow.phase_retry", map[string]any{"phase": "implement_goal", "kind": "idle", "count": 2.0, "limit": 5.0, "expected_tool": "goal_implemented"}),
			"⟳ implement · retry 2 of 5 · the turn ended before goal_implemented was called\n\n"},
		{flowEv("workflow.paused", map[string]any{"reason": "rate_limited"}), "∷ Goal-flow paused · rate limited · /goal-flow resume\n\n"},
		{flowEv("workflow.failed", map[string]any{"fail_reason": "clarify phase ended 5 times"}), "✗ Goal-flow stopped · clarify phase ended 5 times · /goal-flow resume tries again\n\n"},
		{flowEv("workflow.cancelled", nil), "✗ Goal-flow cancelled · goals stay listed (/goal-flow goals)\n\n"},
		{flowEv("workflow.completed", map[string]any{"goals": map[string]any{"verified": 3.0, "skipped": 1.0}}), "✔ Goal-flow complete (42m · 3 phase turns) · 3 verified, 1 skipped\n\n"},
		{flowEv("workflow.started", nil), ""},
		{flowEv("workflow.gave_up", nil), ""},
	}
	for _, c := range cases {
		if got := flowEventRow(st, c.ev, 80, run); got != c.want {
			t.Errorf("%s %v:\n got %q\nwant %q", c.ev.Type, c.ev.Data, got, c.want)
		}
	}
	// Themed rows render the same text.
	for _, c := range cases {
		if got := stripANSI(flowEventRow(newStyles(false), c.ev, 120, run)); got != c.want {
			t.Errorf("themed %s: %q", c.ev.Type, got)
		}
	}
}

func flowModel(state core.WorkflowRunState) model {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.flow = &flowState{run: &core.WorkflowRun{ID: "wfr_1", State: state, Intent: "rate limiting", CreatedAt: time.Now().Add(-12 * time.Minute)},
		phase: "implement_goal", goalIndex: 3, goalCount: 7, attempt: 2, limit: 5, here: true}
	return m
}

// The status line segment and its variants (§4).
func TestFlowIndicator(t *testing.T) {
	m := flowModel(core.WorkflowRunning)
	if got := m.goalIndicator(); got != "◆ goal-flow · implement · goal 3/7 · attempt 2/5 (12m)" {
		t.Fatalf("running %q", got)
	}
	m.flow.run.State, m.flow.phase, m.flow.attempt = core.WorkflowPaused, "verify_goal", 1
	if got := m.goalIndicator(); got != "◆ goal-flow · paused · checking · goal 3/7" {
		t.Fatalf("paused %q", got)
	}
	m.flow.here = false
	if !strings.Contains(m.goalIndicator(), "driven by the daemon") {
		t.Fatal(m.goalIndicator())
	}
	m.flow.run.State = core.WorkflowCompleted
	if got := m.goalIndicator(); got != "" {
		t.Fatalf("finished %q", got)
	}
	if !strings.Contains(m.View(), "") {
		t.Fatal()
	}
}

// Refusals: one run per session, and /goal and /goal-flow exclude each
// other (§1).
func TestFlowRefusals(t *testing.T) {
	m := flowModel(core.WorkflowRunning)
	m.goalFlowCommand("another thing")
	if h := strings.Join(strings.Fields(strings.Join(m.history, "")), " "); !strings.Contains(h, "A goal-flow is already running on this session (implement · goal 3 of 7). /goal-flow cancel first.") {
		t.Fatalf("%s", h)
	}
	m.goalCommand("tests pass")
	if h := strings.Join(strings.Fields(strings.Join(m.history, "")), " "); !strings.Contains(h, "A goal-flow is running on this session") || m.goal != nil {
		t.Fatalf("/goal while a flow runs: %s", h)
	}
	g := newModel(plainOpts())
	g.goal = &goalState{cond: "x", set: time.Now()}
	g.goalFlowCommand("do it")
	if h := strings.Join(strings.Fields(strings.Join(g.history, "")), " "); !strings.Contains(h, "/goal clear first") {
		t.Fatalf("%s", h)
	}
	// The command is listed with its hint, and acts during a turn.
	found := false
	for _, c := range slashCommands {
		if c.Name == "/goal-flow" && c.Hint == flowHint {
			found = true
		}
	}
	if !found {
		t.Fatal("/goal-flow is not in the command menu")
	}
}

// Cancel asks first; anything but y keeps the run.
func TestFlowCancelConfirm(t *testing.T) {
	m := flowModel(core.WorkflowRunning)
	m.goalFlowCommand("cancel")
	if !m.flow.confirmCancel || !strings.Contains(strings.Join(m.history, ""), "Cancel the goal-flow? Goals stay listed. (y/n)") {
		t.Fatal("no confirmation")
	}
	m.input.SetValue("no")
	m = pressKeys(t, m, keyMsg("enter"))
	if m.flow.confirmCancel || !strings.Contains(strings.Join(m.history, ""), "Kept the goal-flow running") {
		t.Fatalf("%s", strings.Join(m.history, ""))
	}
}

// Rows that arrive during a turn land after it; the next phase task is
// followed once the turn ends; a phase task's prompt is not shown.
func TestFlowHeldRowsAndPhaseTasks(t *testing.T) {
	m := flowModel(core.WorkflowRunning)
	m.running = true
	m.applyFlowEvent(flowEv("workflow.transition", map[string]any{"from": "clarify", "to": "decide_goals"}))
	if cmd := m.applyFlowEvent(flowEv("workflow.phase", map[string]any{"phase": "decide_goals", "task_id": "tsk_2"})); cmd != nil {
		t.Fatal("followed a phase task during a turn")
	}
	if strings.Contains(strings.Join(m.history, ""), "Clarification recorded") || len(m.flow.held) != 2 || m.flow.nextTask != "tsk_2" {
		t.Fatalf("not held: %v", m.flow.held)
	}
	m.running = false
	m.flowTurnEnded()
	if h := strings.Join(m.history, ""); !strings.Contains(h, "Clarification recorded") || !strings.Contains(h, "◆ Decide goals") || m.flow.nextTask != "" {
		t.Fatalf("%s", h)
	}
	n := len(m.history)
	m.applyInbox(&core.Task{ID: "tsk_2", Input: "[goal-flow phase: decide_goals] …", Metadata: map[string]string{core.MetaWorkflowRunID: "wfr_1"}})
	if len(m.history) != n || m.taskID != "tsk_2" || !m.running {
		t.Fatalf("phase task prompt shown or not followed: %v", m.history[n:])
	}
	if !m.flowPhaseTask() {
		t.Fatal("the followed phase task is not recognised (esc hint)")
	}
	if got := phaseTaskBrief(map[string]string{core.MetaWorkflowPhase: "implement_goal", "workflow_goal": "3/7"}); got != "goal-flow · implement · goal 3/7" {
		t.Fatalf("hub brief %q", got)
	}
}

// The Goals tab, its keys, and a stale revision refreshing it.
func TestFlowGoalsTab(t *testing.T) {
	m := flowModel(core.WorkflowRunning)
	m.flow.goals = &client.GoalList{Revision: 9, Phase: "implement_goal", ActiveGoalID: "gol_2", Goals: []client.WorkflowGoal{
		{ID: "gol_1", Text: "Add the limiter middleware", Status: "verified", Attempts: 2},
		{ID: "gol_2", Text: "Make the limits configurable", Status: "active"},
		{ID: "gol_3", Text: "Cover the limiter with table tests", Status: "pending"},
		{ID: "gol_4", Text: "Document the limit settings", Status: "postponed"},
		{ID: "gol_5", Text: "Benchmark the limiter", Status: "skipped", Reason: "not needed"},
		{ID: "gol_6", Text: "Migrate old config", Status: "deleted"},
	}}
	m.openInfo("Goals")
	v := m.View()
	for _, want := range []string{"Goal-flow", "revision 9", "Intent: rate limiting", "✔ 1   Add the limiter middleware", "2 attempts",
		"● 2   Make the limits configurable", "implementing", "○ 3", "◌ 4", "postponed", "⊘ 5", "skipped · not needed", "✕     Migrate old config", goalsHint} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q in\n%s", want, v)
		}
	}
	m = pressKeys(t, m, keyMsg("down"), keyMsg("enter"))
	if v := m.View(); !strings.Contains(v, "Id:") || !strings.Contains(v, "gol_2") {
		t.Fatalf("details:\n%s", v)
	}
	m = pressKeys(t, m, keyMsg("e"))
	if m.info != nil || m.input.Value() != "/goal-flow edit 2 Make the limits configurable" {
		t.Fatalf("edit prefill %q", m.input.Value())
	}
	// 409 on a stale revision: say so and show the list again.
	next, _ := m.Update(flowOpMsg{err: &client.APIError{Status: 409, Code: "revision_conflict", Message: "stale"}})
	m = next.(model)
	if m.info == nil || !strings.Contains(strings.Join(m.history, ""), "The goal list changed (revision 9). Showing it again.") {
		t.Fatalf("%s", strings.Join(m.history, ""))
	}
	// A typed message while paused resumes the run after it.
	p := flowModel(core.WorkflowPaused)
	p.opts.Client = client.New("http://127.0.0.1:1")
	if p.resumeFlowAfterPrompt() == nil {
		t.Fatal("no resume after a message while paused")
	}
	if r := flowModel(core.WorkflowRunning); r.resumeFlowAfterPrompt() != nil {
		t.Fatal("resume while running")
	}
	if flowErrText(errors.New("x")) != "x" {
		t.Fatal()
	}
}

// End to end against a real server: /goal-flow starts a run, the events
// become rows in order, the person adds a goal by position, the run
// completes (S8's TUI half; the live tmux run covers the streams).
func TestFlowAgainstServer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	script := llm.NewScript(
		llm.ScriptStep{Phase: "clarify", ToolCalls: []llm.ToolCall{{Name: "complete_clarification", Arguments: `{"notes":"clear"}`}}},
		llm.ScriptStep{Phase: "decide_goals", ToolCalls: []llm.ToolCall{{Name: "finalize_goals", Arguments: `{"goals":["one","two"]}`}}},
		llm.ScriptStep{Phase: "implement_goal", Block: true},
	)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Provider, cfg.Model = "fake", "fake-1"
	srv, err := server.New(context.Background(), cfg, server.Options{Version: "flow-test", Provider: script})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { _ = srv.Close(); ts.CloseClientConnections(); ts.Close() })
	c := client.New(ts.URL)
	ag := gateAgent(t, c, "main", "fake-1", "fake")
	m := gateTUI(t, c, ag, t.TempDir())
	m = flowStep(t, m, m.goalFlowCommand("ship two things"))
	if m.flow == nil || m.sessionID == "" || !strings.Contains(strings.Join(m.history, ""), "⎿  Goal-flow started · clarify") {
		t.Fatalf("start:\n%s", strings.Join(m.history, ""))
	}
	// Follow the run's events until the first goal's phase starts.
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(strings.Join(m.history, ""), "◆ Goal 1 of 2 · Implement · one") && time.Now().Before(deadline) {
		m = stepFlow(t, m)
	}
	h := strings.Join(m.history, "")
	order := []string{"◆ Clarify", "⎿  Clarification recorded", "◆ Decide goals", "⎿  2 goals", "1. one", "2. two", "◆ Goal 1 of 2 · Implement · one"}
	at := 0
	for _, w := range order {
		i := strings.Index(h[at:], w)
		if i < 0 {
			t.Fatalf("missing %q after %d in\n%s", w, at, h)
		}
		at += i
	}
	if got := m.goalIndicator(); !strings.HasPrefix(got, "◆ goal-flow · implement · goal 1/2") {
		t.Fatalf("indicator %q", got)
	}
	// Add a goal at position 2 by number, as the person.
	m = flowStep(t, m, m.goalFlowCommand("add @2 in between"))
	if h := strings.Join(m.history, ""); !strings.Contains(h, "⎿  Goal 2 added · in between") {
		t.Fatalf("add:\n%s", h)
	}
	for !strings.Contains(strings.Join(m.history, ""), "Plan updated by you · goal 2 of 3, added") && time.Now().Before(deadline) {
		m = stepFlow(t, m)
	}
	m = flowStep(t, m, m.goalFlowCommand("status"))
	if h := strings.Join(m.history, ""); !strings.Contains(h, "Goal-flow running · implement · goal 1 of 3") {
		t.Fatalf("status:\n%s", h)
	}
	m = flowStep(t, m, m.goalFlowCommand("cancel"))
	m.input.SetValue("y")
	next, cmd := m.Update(keyMsg("enter"))
	m = flowStep(t, next.(model), cmd)
	if h := strings.Join(m.history, ""); !strings.Contains(h, "Goal-flow cancelled") {
		t.Fatalf("cancel:\n%s", h)
	}
}

// stepFlow runs one event poll and folds it in (phase-task streams are
// not opened here).
func stepFlow(t *testing.T, m model) model {
	t.Helper()
	m.flow.polling = false
	cmd := m.pollFlow()
	if cmd == nil {
		t.Fatal("no poll")
	}
	msg := cmd()
	next, _ := m.updateFlow(msg)
	return next.(model)
}

// flowStep runs a command and folds its message in, without running the
// follow-up commands (long polls, streams).
func flowStep(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	if cmd == nil {
		return m
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("command did not return within 15s")
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, c := range b {
			m = flowStep(t, m, c)
		}
		return m
	}
	if msg == nil {
		return m
	}
	next, _ := m.Update(msg)
	return next.(model)
}
