package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// A teammate has one row for all its turns: its first task names it, the
// newest one says what it does.
func TestTeammateIsOneRow(t *testing.T) {
	at := time.Now()
	task := func(id, session, mate string, n int) *core.Task {
		return &core.Task{ID: id, SessionID: session, CreatedAt: at.Add(time.Duration(n) * time.Second), Metadata: map[string]string{"teammate": mate}}
	}
	rows, later := foldTeammates([]*core.Task{task("a1", "sa", "ann", 1), task("x", "", "", 2), task("y", "", "", 3),
		task("b1", "sb", "bob", 4), task("a3", "sa", "ann", 6), task("a2", "sa", "ann", 5)})
	got := ""
	for _, r := range rows {
		got += r.ID + " "
	}
	if got != "a1 x y b1 " || later["a1"] == nil || later["a1"].ID != "a3" || later["b1"] != nil {
		t.Errorf("rows %s later %v", got, later)
	}
}

// Idle teammates keep a row while anybody works and 30 seconds longer; past
// three they share one, which enter opens and esc closes.
func TestIdleTeammateRows(t *testing.T) {
	m := newModel(Options{})
	m.width, m.rootTasks = 60, []string{"r"}
	for i := range 5 {
		m.subagents = append(m.subagents, subagentEntry{TaskID: fmt.Sprint("t", i), ParentTaskID: "r", Teammate: fmt.Sprint("mate", i),
			State: core.TaskCompleted, Finished: time.Now(), Brief: "Look"})
	}
	panel := func() string { s, _ := m.renderAgentPanel(60); return s }
	if s := panel(); strings.Count(s, "Idle · Look") != 3 || !strings.Contains(s, "◯ 2 idle agents") {
		t.Errorf("five idle:\n%s", s)
	}
	m.panelFocus = true
	m.selectRow(4)
	m.handlePanelKey("enter")
	if s := panel(); strings.Count(s, "Idle · Look") != 5 || strings.Contains(s, "idle agents") {
		t.Errorf("opened:\n%s", s)
	}
	m.handlePanelKey("esc")
	if s := panel(); !m.panelFocus || !strings.Contains(s, "2 idle agents") {
		t.Errorf("closed:\n%s", s)
	}
	m.panelFocus, m.panelSelKey = false, ""
	for i := range m.subagents {
		m.subagents[i].Finished = time.Now().Add(-time.Minute)
	}
	if s := panel(); s != "" {
		t.Errorf("idle for a minute:\n%s", s)
	}
	m.subagents[0].State = core.TaskRunning
	if s := panel(); !strings.Contains(s, "mate0") || !strings.Contains(s, "mate1") {
		t.Errorf("one works again:\n%s", s)
	}
	m.rootTasks = []string{"1", "2", "3", "4", "5", "6", "7"}
	if s := panel(); !strings.Contains(s, "mate0") {
		t.Errorf("seven turns later:\n%s", s)
	}
}

// The prompt of a teammate says which one asks: several may be of one kind.
func TestTeammateNameInItsPrompt(t *testing.T) {
	m := newModel(Options{})
	m.subagents = []subagentEntry{{TaskID: "t1", Name: "coder", Teammate: "ann"}, {TaskID: "t2", Name: "coder"}}
	if a, b := m.askingAgent("t1"), m.askingAgent("t2"); a != "ann" || b != "coder" {
		t.Errorf("%q %q", a, b)
	}
}
