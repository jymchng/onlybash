package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// A turn that starts agents is often over before they begin. The panel looks on
// until each has its row; it stayed empty, and /tasks said that nothing runs.
func TestAgentsThatStartAfterTheTurn(t *testing.T) {
	m := newModel(Options{})
	now := time.Now()
	row := func(call string) *agentRow {
		return &agentRow{CallID: call, Turn: "tsk_1", Background: true, Ended: true, Started: now}
	}
	m.agentRows = map[string]*agentRow{"c1": row("c1"), "c2": row("c2"), "c3": {CallID: "c3", Turn: "tsk_1", Ended: true, Started: now}}
	if !m.needsPolling() {
		t.Error("nobody looks for the two agents")
	}
	m.agentRows["c1"].ChildTaskID = "t1"
	m.mergeSubagents([]subagentEntry{{TaskID: "t1", ParentTaskID: "tsk_1", State: core.TaskCompleted}})
	if !m.needsPolling() {
		t.Error("nobody looks for the second")
	}
	m.mergeSubagents([]subagentEntry{{TaskID: "t1", ParentTaskID: "tsk_1", State: core.TaskCompleted}, {TaskID: "t2", ParentTaskID: "tsk_1", State: core.TaskCompleted}})
	if m.needsPolling() {
		t.Error("looks on for nothing")
	}
	m.subagents = nil
	if agentsStarting(&m, now.Add(time.Hour)) {
		t.Error("waits for ever for one that never came")
	}

	// The tick that finds nothing to do ends the loop, so the next turn can
	// start it again.
	m.agentRows, m.polling = nil, true
	if next, _ := m.Update(notifyTickMsg{}); next.(model).polling {
		t.Error("the loop is over and still counts as running")
	}
}

// An agent that waits for a rate limit says so; its row kept the last command.
func TestAgentRowSaysThatItWaits(t *testing.T) {
	e := subagentEntry{TaskID: "t1", State: core.TaskRunning, Brief: "Look"}
	at := time.Now().Add(-time.Minute)
	e.absorbEvents("t1", []*core.Event{{Seq: 1, Type: "tool.start", Data: map[string]any{"tool": "bash", "command": "sleep 6"}},
		{Seq: 2, Type: "model.retry", At: at, Data: map[string]any{"status": 429.0, "delay_ms": 5000.0, "attempt": 1.0, "max_attempts": 10.0}}})
	if got := e.label(); !strings.HasPrefix(got, "Rate limited · ") || !strings.HasSuffix(got, " · attempt 2/10") {
		t.Errorf("row %q", got)
	}
	e.absorbEvents("t1", []*core.Event{{Seq: 3, Type: "model.delta"}})
	if got := e.label(); got != "Bash(sleep 6)" {
		t.Errorf("row %q", got)
	}
}

// What agents cost belongs to the conversation: /usage named the turns only.
func TestAgentsCost(t *testing.T) {
	m := newModel(plainOpts())
	m.launched, m.sessCost = time.Now().Add(-time.Minute), 0.02
	e := subagentEntry{TaskID: "t1", State: core.TaskRunning, Created: time.Now()}
	e.absorbEvents("t1", []*core.Event{{Seq: 1, Type: "turn.start", Data: map[string]any{"budget": map[string]any{"used_cost": 1.0, "used_tokens": 1200.0}}}})
	if e.cost() != 1 || e.Tokens != 1200 {
		t.Errorf("at work: %v, %d", e.cost(), e.Tokens)
	}
	first := []*core.Event{{Seq: 2, Type: "task.completed", Data: map[string]any{"cost_usd": 1.5}}}
	e.absorbEvents("t1", first)
	e.absorbEvents("t2", []*core.Event{{Seq: 1, Type: "task.completed", Data: map[string]any{"cost_usd": 0.5}}}) // it went on
	e.absorbEvents("t1", first)
	old := subagentEntry{TaskID: "t0", Created: m.launched.Add(-time.Hour), costs: map[string]float64{"t0": 9}}
	m.subagents = []subagentEntry{old, e}
	if got := sessionCostText(&m); got != "$2.0200 · $2.00 of it by agents" {
		t.Errorf("%q", got)
	}
}

// The warnings of a started agent were on its event and shown nowhere.
func TestAgentWarnings(t *testing.T) {
	m := newModel(plainOpts())
	for range 2 {
		agentWarnings(&m, &core.Event{Type: "subagent.started", Data: map[string]any{"agent_name": "one", "warnings": []any{"it works in your folder"}}})
	}
	if got := stripANSI(strings.Join(m.history, "")); strings.Count(got, "⚠ one: it works in your folder") != 1 {
		t.Errorf("%q", got)
	}
}

// The time in the row of a subagent at work counts on while the main
// conversation is idle, and no clock runs when none is at work.
func TestASubagentsTimeCountsWhileMainIsIdle(t *testing.T) {
	m := newModel(plainOpts())
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.counting {
		t.Fatal("a clock without a subagent")
	}
	m.subagents = []subagentEntry{{TaskID: "t1", State: core.TaskRunning, Brief: "Look", Created: time.Now()}}
	m = update(t, m, notifyDebounceMsg{})
	for range 2 {
		if m.running || !m.counting {
			t.Fatalf("running %v, a clock %v", m.running, m.counting)
		}
		m = update(t, m, countdownMsg{})
	}
	m.subagents[0].Created = time.Now().Add(-9 * time.Second)
	if panel, _ := m.renderAgentPanel(100); !strings.Contains(panel, "9s") {
		t.Errorf("%q", panel)
	}
	m.subagents[0].State, m.subagents[0].Finished = core.TaskCompleted, time.Now()
	if m = update(t, m, countdownMsg{}); m.counting {
		t.Error("the clock goes on after the last one ended")
	}
}
