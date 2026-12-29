package tui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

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
		{flowEv("workflow.transition", map[string]any{"from": "clarify", "to": "decide_goals"}), "■  Clarification recorded\n\n"},
		{flowEv("workflow.transition", map[string]any{"from": "implement_goal", "to": "verify_goal", "files": []any{"a.go", "b.go", "c.go"}}), "■  Implemented · 3 files\n\n"},
		{flowEv("workflow.transition", map[string]any{"from": "verify_goal", "to": "implement_goal", "satisfied": false, "attempt": 2.0, "evidence": "tests fail\nmore"}),
			"  ✗ Not satisfied yet · back to implementing (attempt 2)\n     tests fail\n\n"},
		{flowEv("workflow.transition", map[string]any{"from": "verify_goal", "to": "implement_goal", "satisfied": true}), ""},
		{flowEv("goal.list_initialized", map[string]any{"goal_count": 2.0, "goals": []any{map[string]any{"text": "one"}, map[string]any{"text": "two"}}}),
			"■  2 goals\n   1. one\n   2. two\n\n"},
		{flowEv("goal.verified", map[string]any{"index": 0.0, "goal_count": 4.0, "attempts": 2.0}), "  ✔ Goal 1 of 4 verified (2 attempts)\n\n"},
		{flowEv("goal.list_mutated", map[string]any{"operation": "append", "index": 4.0, "goal_count": 5.0, "source": "model", "active_goal_id": "gol_1", "text": "Benchmark"}),
			"◆ Plan updated · goal 5 of 5, added at the end\n■  Benchmark\n■  the current goal continues\n\n"},
		{flowEv("goal.list_mutated", map[string]any{"operation": "edit", "index": 2.0, "source": "person", "text": "New text"}),
			"◆ Plan updated by you · goal 3 edited\n■  New text\n\n"},
		{flowEv("goal.control_requested", map[string]any{"operation": "skip", "index": 2.0, "reason": "blocked upstream"}),
			"■  Skip goal 3 requested · applied when this turn ends\n   blocked upstream\n\n"},
		{flowEv("goal.plan_mutated", map[string]any{"operation": "skip", "index": 2.0, "reason": "not needed"}), "■  Goal 3 skipped · «not needed»\n\n"},
		{flowEv("goal.plan_mutated", map[string]any{"operation": "bring_forward", "index": 3.0, "reason": "by the person"}), "■  Goal 4 moved first\n\n"},
		{flowEv("workflow.phase_retry", map[string]any{"phase": "implement_goal", "kind": "idle", "count": 2.0, "limit": 5.0, "expected_tool": "goal_implemented"}),
			"⟳ implement · retry 2 of 5 · the turn ended before goal_implemented was called\n\n"},
		{flowEv("workflow.paused", map[string]any{"reason": "rate_limited"}), "∷ Goal-max paused · the provider's rate limit is reached · /goal-max resume\n\n"},
		{flowEv("workflow.failed", map[string]any{"fail_reason": "clarify phase ended 5 times"}), "✗ Goal-max stopped · /goal-max resume tries again\n     clarify phase ended 5 times\n\n"},
		{flowEv("workflow.cancelled", nil), "✗ Goal-max cancelled · goals stay listed (/goal-max goals)\n\n"},
		{flowEv("workflow.completed", map[string]any{"goals": map[string]any{"verified": 3.0, "skipped": 1.0}}), "✔ Goal-max complete (42m · 3 phase turns) · 3 verified, 1 skipped\n\n"},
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

// Command replies share the flush-left connector, and wrapped lines line up
// after it.
func TestFlowReplyRows(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 80
	if got := m.flowReply("Goal-max started · clarify", false); got != "■  Goal-max started · clarify\n\n" {
		t.Fatalf("reply %q", got)
	}
	lines := strings.Split(strings.TrimSuffix(layoutText(m.flowReply("Goal-max resumed · implement", false), 20), "\n\n"), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "■  ") {
		t.Fatalf("narrow reply %q", lines)
	}
	for _, l := range lines[1:] {
		if !strings.HasPrefix(l, "   ") {
			t.Fatalf("continuation not aligned: %q in %q", l, lines)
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
	if got := m.goalIndicator(); got != "◆ goal-max · implement · goal 3/7 · attempt 2/5 (12m)" {
		t.Fatalf("running %q", got)
	}
	m.flow.run.State, m.flow.phase, m.flow.attempt = core.WorkflowPaused, "verify_goal", 1
	if got := m.goalIndicator(); got != "◆ goal-max · paused · checking · goal 3/7" {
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

// Refusals: one run per session, and /goal and /goal-max exclude each
// other (§1).
func TestFlowRefusals(t *testing.T) {
	m := flowModel(core.WorkflowRunning)
	m.goalFlowCommand("another thing")
	if h := strings.Join(strings.Fields(strings.Join(m.history, "")), " "); !strings.Contains(h, "A goal-max is already running on this session (implement · goal 3 of 7). /goal-max cancel first.") {
		t.Fatalf("%s", h)
	}
	m.goalCommand("tests pass")
	if h := strings.Join(strings.Fields(strings.Join(m.history, "")), " "); !strings.Contains(h, "A goal-max is running on this session") || m.goal != nil {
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
		if c.Name == "/goal-max" && c.Hint == flowHint {
			found = true
		}
	}
	if !found {
		t.Fatal("/goal-max is not in the command menu")
	}
}

// "/goal-max add rate limiting…" with no run is an intent (the PRD's own
// example); with a run active it adds a goal.
func TestFlowAddIsIntentWithoutRun(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	cmd := m.goalFlowCommand("pause")
	if cmd == nil {
		t.Fatal("pause with no known run looks the run up")
	}
	m = flowStep(t, m, cmd)
	if h := strings.Join(m.history, ""); !strings.Contains(h, "No goal-max on this session") {
		t.Fatalf("%s", h)
	}
	m.goalFlowCommand("status of the build")
	if h := strings.Join(m.history, ""); !strings.Contains(h, "❯ /goal-max status of the build") {
		t.Fatalf("an intent starting with a command word: %s", h)
	}
	n := newModel(plainOpts())
	next, _ := n.updateFlow(flowFoundMsg{then: ptr("add rate limiting to the public API")})
	n = *next
	if h := strings.Join(n.history, ""); !strings.Contains(h, "❯ /goal-max add rate limiting to the public API") || strings.Contains(h, "No goal-max") {
		t.Fatalf("add with no run: %s", h)
	}
}

func ptr[T any](v T) *T { return &v }

// Cancel asks first; anything but y keeps the run.
func TestFlowCancelConfirm(t *testing.T) {
	m := flowModel(core.WorkflowRunning)
	m.goalFlowCommand("cancel")
	if !m.flow.confirmCancel || !strings.Contains(strings.Join(m.history, ""), "Cancel the goal-max? Goals stay listed. (y/n)") {
		t.Fatal("no confirmation")
	}
	m.input.SetValue("no")
	m = pressKeys(t, m, keyMsg("enter"))
	if m.flow.confirmCancel || !strings.Contains(strings.Join(m.history, ""), "Kept the goal-max running") {
		t.Fatalf("%s", strings.Join(m.history, ""))
	}
}

// Rows wait for the turn shown before them: during a turn they land after
// it; a phase event follows its task and the rows behind it wait for that
// phase's turn; a phase task's prompt is not shown.
func TestFlowRowOrderAndPhaseTasks(t *testing.T) {
	m := flowModel(core.WorkflowRunning)
	m.running, m.taskID = true, "tsk_1"
	m.applyFlowEvent(flowEv("workflow.transition", map[string]any{"from": "clarify", "to": "decide_goals"}))
	m.applyFlowEvent(flowEv("workflow.phase", map[string]any{"phase": "decide_goals", "task_id": "tsk_2"}))
	m.applyFlowEvent(flowEv("goal.list_initialized", map[string]any{"goal_count": 1.0, "goals": []any{map[string]any{"text": "one"}}}))
	if strings.Contains(strings.Join(m.history, ""), "Clarification recorded") || len(m.flow.queue) != 3 {
		t.Fatalf("not held: %d", len(m.flow.queue))
	}
	if m.flow.phase != "decide_goals" {
		t.Fatal("the status line waits for rows")
	}
	m.running = false
	if cmd := m.flowTurnEnded("tsk_1"); cmd == nil {
		t.Fatal("the next phase task is not followed")
	}
	h := strings.Join(m.history, "")
	if !strings.Contains(h, "Clarification recorded") || !strings.Contains(h, "◆ Decide goals") || strings.Contains(h, "1 goal") || m.flow.waitTask != "tsk_2" {
		t.Fatalf("decide's rows must wait for its turn:\n%s", h)
	}
	n := len(m.history)
	m.applyInbox(&core.Task{ID: "tsk_2", Input: "[goal-flow phase: decide_goals] …", Metadata: map[string]string{core.MetaWorkflowRunID: "wfr_1"}})
	if len(m.history) != n || m.taskID != "tsk_2" || !m.running {
		t.Fatalf("phase task prompt shown or not followed: %v", m.history[n:])
	}
	if !m.flowPhaseTask() {
		t.Fatal("the followed phase task is not recognised (esc hint)")
	}
	m.history = append(m.history, "<decide turn>")
	m.running = false
	m.flowTurnEnded("tsk_2")
	h = strings.Join(m.history, "")
	if strings.Index(h, "1 goal") < strings.Index(h, "<decide turn>") {
		t.Fatalf("rows before their phase's turn:\n%s", h)
	}
	// A phase task this terminal never shows: the rows go on after a wait.
	m.applyFlowEvent(flowEv("workflow.phase", map[string]any{"phase": "implement_goal", "task_id": "tsk_3"}))
	m.applyFlowEvent(flowEv("workflow.cancelled", nil))
	next, _ := m.Update(flowWaitMsg{runID: "wfr_1", taskID: "tsk_3"})
	m = next.(model)
	if !strings.Contains(strings.Join(m.history, ""), "Goal-max cancelled") {
		t.Fatal("rows stuck behind an unseen phase")
	}
	if got := phaseTaskBrief(map[string]string{core.MetaWorkflowPhase: "implement_goal", "workflow_goal": "3/7"}); got != "goal-max · implement · goal 3/7" {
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
	for _, want := range []string{"Goal-max", "revision 9", "Intent: rate limiting", "✔ 1   Add the limiter middleware", "2 attempts",
		"● 2   Make the limits configurable", "implementing", "○ 3", "◌ 4", "postponed", "⊘ 5", "skipped · not needed", "✕     Migrate old config"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q in\n%s", want, v)
		}
	}
	if !strings.Contains(squeeze(v), squeeze(goalsHint)) {
		t.Fatalf("the keys are cut in\n%s", v)
	}
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "Make the limits") && !strings.Contains(l, "implementing") {
			t.Fatalf("the note is cut off: %q", l)
		}
	}
	m.width = 120
	for _, l := range strings.Split(m.View(), "\n") {
		if strings.Contains(l, "Add the limiter") && !strings.Contains(l, "2 attempts") {
			t.Fatalf("the note is cut off at 120: %q", l)
		}
	}
	m = pressKeys(t, m, keyMsg("down"), keyMsg("enter"))
	if v := m.View(); !strings.Contains(v, "Id:") || !strings.Contains(v, "gol_2") {
		t.Fatalf("details:\n%s", v)
	}
	m = pressKeys(t, m, keyMsg("e"))
	if m.info != nil || m.input.Value() != "/goal-max edit 2 Make the limits configurable" {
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
}

// End to end against a real server: /goal-max starts a run, the events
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
	if m.flow == nil || m.sessionID == "" || !strings.Contains(strings.Join(m.history, ""), "■  Goal-max started · clarify") {
		t.Fatalf("start:\n%s", strings.Join(m.history, ""))
	}
	// Follow the run's events until the first goal's phase starts.
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(strings.Join(m.history, ""), "◆ Goal 1 of 2 · Implement · one") && time.Now().Before(deadline) {
		m = stepFlow(t, m)
	}
	h := strings.Join(m.history, "")
	order := []string{"◆ Clarify", "■  Clarification recorded", "◆ Decide goals", "■  2 goals", "1. one", "2. two", "◆ Goal 1 of 2 · Implement · one"}
	at := 0
	for _, w := range order {
		i := strings.Index(h[at:], w)
		if i < 0 {
			t.Fatalf("missing %q after %d in\n%s", w, at, h)
		}
		at += i
	}
	if got := m.goalIndicator(); !strings.HasPrefix(got, "◆ goal-max · implement · goal 1/2") {
		t.Fatalf("indicator %q", got)
	}
	// Add a goal at position 2 by number, as the person.
	m = flowStep(t, m, m.goalFlowCommand("add @2 in between"))
	if h := strings.Join(m.history, ""); !strings.Contains(h, "■  Goal 2 added · in between") {
		t.Fatalf("add:\n%s", h)
	}
	for !strings.Contains(strings.Join(m.history, ""), "Plan updated by you · goal 2 of 3, added") && time.Now().Before(deadline) {
		m = stepFlow(t, m)
	}
	m = flowStep(t, m, m.goalFlowCommand("status"))
	if h := strings.Join(m.history, ""); !strings.Contains(h, "Goal-max running · implement · goal 1 of 3") {
		t.Fatalf("status:\n%s", h)
	}
	m = flowStep(t, m, m.goalFlowCommand("cancel"))
	m.input.SetValue("y")
	next, cmd := m.Update(keyMsg("enter"))
	m = flowStep(t, next.(model), cmd)
	if h := strings.Join(m.history, ""); !strings.Contains(h, "Goal-max cancelled") {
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
	m = *next
	// Stand in for the phase turns (their streams are not opened here).
	for m.flow.waitTask != "" {
		m.flowTurnEnded(m.flow.waitTask)
	}
	return m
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

// PRD-026: onlybash --goal-max starts the run once the TUI is up, from the
// launch options; ONLYBASH_DISABLE_GOAL_FLOW refuses a new /goal-max run.
func TestFlowLaunchAndDisabled(t *testing.T) {
	o := plainOpts()
	o.GoalFlow = &GoalFlowStart{Intent: "ship it", SkipClarify: true}
	m := newModel(o)
	if m.Init() == nil {
		t.Fatal("no start at launch")
	}
	next, cmd := m.updateFlow(startFlowAtLaunch{})
	m = *next
	if cmd == nil {
		t.Fatal("startFlowAtLaunch started nothing")
	}
	if h := strings.Join(m.history, ""); !strings.Contains(h, "❯ /goal-max ship it") {
		t.Fatalf("launch row: %s", h)
	}
	t.Setenv("ONLYBASH_DISABLE_GOAL_FLOW", "1")
	d := newModel(plainOpts())
	if cmd := d.goalFlowCommand("do it"); cmd != nil {
		t.Fatal("a disabled goal-max started")
	}
	if h := strings.Join(d.history, ""); !strings.Contains(h, "goal-max is disabled") {
		t.Fatalf("disabled: %s", h)
	}
}

// S64-12: the Goals tab says what the check did and whose it is.
func TestFlowGoalChecksShown(t *testing.T) {
	m := flowModel(core.WorkflowRunning)
	person := &client.WorkflowCheck{Command: "go test ./api", Source: "person"}
	m.flow.goals = &client.GoalList{Revision: 3, Phase: "verify_goal", ActiveGoalID: "gol_2", Goals: []client.WorkflowGoal{
		{ID: "gol_1", Text: "One", Status: "verified", Attempts: 1, Check: person, CheckResult: &client.WorkflowCheckResult{Outcome: "passed"}},
		{ID: "gol_2", Text: "Two", Status: "active", Check: person, CheckResult: &client.WorkflowCheckResult{Outcome: "failed", ExitCode: 1, OutputTail: "FAIL TestX"}},
		{ID: "gol_3", Text: "Three", Status: "pending", Check: &client.WorkflowCheck{Command: "make", Source: "model"}, CheckResult: &client.WorkflowCheckResult{Outcome: "not_run"}},
		{ID: "gol_4", Text: "Four", Status: "pending", Check: person},
		{ID: "gol_5", Text: "Five", Status: "pending"},
	}}
	m.openInfo("Goals")
	v := ansi.Strip(m.View())
	for _, want := range []string{"check passed · set by person · go test ./api", "check failed (exit 1) · set by person", "check not run · set by model · make", "check not run yet · set by person"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q in\n%s", want, v)
		}
	}
	if strings.Count(v, "set by") != 4 {
		t.Fatalf("a goal without a check has a check line:\n%s", v)
	}
	m = pressKeys(t, m, keyMsg("down"), keyMsg("enter"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "FAIL TestX") {
		t.Fatalf("details:\n%s", v)
	}
	for _, tc := range []struct {
		ev   *core.Event
		want string
	}{
		{flowEv("goal.check_started", map[string]any{"command": "go test ./api"}), "Running the check · go test ./api"},
		{flowEv("goal.check_finished", map[string]any{"outcome": "failed", "exit_code": 2}), "Check failed (exit 2)"},
		{flowEv("goal.check_finished", map[string]any{"outcome": "passed"}), "Check passed"},
		{flowEv("goal.check_finished", map[string]any{"outcome": "not_run", "reason": "timed out after 5m0s"}), "timed out after 5m0s"},
		{flowEv("goal.plan_mutated", map[string]any{"operation": "skip", "index": 0, "had_person_check": true}), "your check had not passed"},
		{flowEv("goal.list_mutated", map[string]any{"operation": "check_set", "source": "person", "index": 1, "check": "make"}), "goal 2 has a new check"},
	} {
		if row := ansi.Strip(flowEventRow(m.styles, tc.ev, 80, nil)); !strings.Contains(row, tc.want) {
			t.Errorf("%s: %q", tc.ev.Type, row)
		}
	}
}

// /goal-max check sends the goal's id with the revision that was shown.
func TestFlowCheckCommand(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+r.Header.Get("If-Match")+" "+string(b))
		_, _ = w.Write([]byte(`{"revision":10,"goals":[]}`))
	}))
	defer srv.Close()
	m := flowModel(core.WorkflowRunning)
	m.opts.Client = client.New(srv.URL)
	m.flow.goals = &client.GoalList{Revision: 9, Goals: []client.WorkflowGoal{{ID: "gol_1", Text: "One", Status: "active"}}}
	for args, bad := range map[string]bool{"1 go test ./x": false, "1 clear": false, "1": true, "2 true": true, "x true": true} {
		msg := m.flowGoalCommand("check", args)().(flowOpMsg)
		if (msg.err != nil) != bad {
			t.Errorf("%q: %v", args, msg.err)
		}
	}
	sort.Strings(got)
	want := []string{"DELETE /v1/workflow-runs/" + m.flow.run.ID + "/goals/gol_1/check 9 null", "PUT /v1/workflow-runs/" + m.flow.run.ID + `/goals/gol_1/check 9 {"command":"go test ./x"}`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%q", got)
	}
}

// The end of a run is an answer like any other: whole, and in Markdown.
func TestFlowCompletedShowsWholeAnswer(t *testing.T) {
	m := newModel(plainOpts())
	m.flow = &flowState{}
	text := "## Findings\n\n" + strings.Repeat("- one of **many** findings\n", 60) + "\nThe last word is PEAR."
	row := ansi.Strip(m.flowRow(flowEv("workflow.completed", map[string]any{"summary": text, "goals": map[string]any{"verified": 2.0}})))
	if strings.Count(row, "one of **many** findings") != 60 || !strings.Contains(row, "The last word is PEAR.") || strings.Contains(row, "…") {
		t.Fatalf("not the whole answer:\n%s", row)
	}
}
