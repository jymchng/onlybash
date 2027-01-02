package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func checkedEvent(kind string) *core.Event {
	data := map[string]any{"kept": true, "goal": "two.txt exists", "reason": "two.txt is missing.", "turns": 3.0, "elapsed_ms": 61000.0, "met": false, "impossible": false, "idle": false, "limit": false}
	if kind != "" {
		data[kind] = true
	}
	return &core.Event{Type: "goal.checked", TaskID: "tsk_1", Data: data}
}

// A terminal that leaves a session of the background hands its goal over; any
// other one pauses it.
func TestGoalIsHandedOverOnLeaving(t *testing.T) {
	for name, c := range map[string]struct {
		leave          func(m *model)
		acked          bool
		driver, status string
	}{
		"/background":      {func(m *model) { m.backgrounded = &BackgroundedError{SessionID: "ses_a"} }, true, core.GoalKept, core.GoalActive},
		"not stored yet":   {func(m *model) { m.backgrounded = &BackgroundedError{SessionID: "ses_a"} }, false, core.GoalKept, core.GoalActive},
		"attached":         {func(m *model) { m.opts.Attached = true }, true, core.GoalKept, core.GoalActive},
		"/stop":            {func(m *model) { m.backgrounded = &BackgroundedError{SessionID: "ses_a", Stopped: true} }, true, "tui_me", core.GoalPaused},
		"an ordinary exit": {func(m *model) {}, true, "tui_me", core.GoalPaused},
	} {
		t.Run(name, func(t *testing.T) {
			d, cl := newGoalDaemon(t)
			m := goalModel(cl, false)
			m.sessionID, m.clientID, m.goalSyncedSID = "ses_a", "tui_me", "ses_a"
			m.goal = &goalState{cond: "two.txt exists", set: time.Now(), acked: c.acked, checking: true}
			if c.acked {
				d.goals["ses_a"] = &core.SessionGoal{Condition: "two.txt exists", Status: core.GoalActive, Driver: "tui_me"}
			}
			c.leave(&m)
			pauseGoalsOnExit(context.Background(), &m)
			if g := d.goal("ses_a"); g == nil || g.Driver != c.driver || g.Status != c.status {
				t.Errorf("the goal is %+v", g)
			}
		})
	}
}

// In a session of the background /goal is the server's from the start, and the
// terminal shows what the checks say without driving anything.
func TestGoalOfAnAttachedSession(t *testing.T) {
	d, c := newGoalDaemon(t)
	m := goalModel(c, false)
	m.sessionID, m.opts.Attached = "ses_a", true
	m, follow := runFollow(t, m, m.goalCommand("two.txt exists"))
	for _, f := range follow {
		m = run(t, m, f)
	}
	if g := d.goal("ses_a"); g == nil || g.Driver != core.GoalKept || m.goal != nil || !m.running || len(d.sent) != 1 || d.sent[0] != goalPrompt("two.txt exists") {
		t.Fatalf("goal %+v, here %+v, sent %q", g, m.goal, d.sent)
	}
	if ind := m.goalIndicator(); !strings.Contains(ind, "/goal active") {
		t.Errorf("indicator %q", ind)
	}
	m.handleEvent(checkedEvent(""))
	m.handleEvent(checkedEvent("idle"))
	m.showGoalLast()
	if h := strings.Join(m.history, ""); !strings.Contains(h, "Goal not met yet: two.txt is missing.") || !strings.Contains(h, "Goal paused: the last answers used no tool") || !strings.Contains(m.goalIndicator(), "paused") {
		t.Errorf("%q\n%s", m.goalIndicator(), h)
	}
	m.answer = "All done here."
	m.taskID = "tsk_1"
	m.handleEvent(checkedEvent("met"))
	m = update(t, m, resultMsg{final: &core.Event{Type: "task.completed", TaskID: "tsk_1", Data: map[string]any{}}, res: &client.TaskResult{Output: "All done here."}})
	if h := strings.Join(m.history, ""); strings.Count(h, "All done here.") != 1 || strings.Index(h, "All done here.") > strings.Index(h, "Goal achieved") {
		t.Errorf("the last answer is not once, before the verdict:\n%s", h)
	}
	if h := strings.Join(m.history, ""); !strings.Contains(h, "✔ Goal achieved (1m 1s · 3 turns") || m.goalIndicator() != "" {
		t.Errorf("%q\n%s", m.goalIndicator(), h)
	}

	// /clear removes it, like a goal of this terminal's own.
	m.running, m.mainRemote = false, d.goal("ses_a")
	m = run(t, m, m.clearRemoteGoal())
	if d.goal("ses_a") != nil || m.keptGoal() != nil {
		t.Error("the goal is still there")
	}
	d.goals["ses_a"] = &core.SessionGoal{Condition: "two.txt exists", Status: core.GoalActive, Driver: core.GoalKept}

	// What the server stores is seen here, a goal of this terminal's own stays.
	m.applyViewPermission(viewPermissionMsg{sessionID: "ses_a", goal: &core.SessionGoal{Condition: "two.txt exists", Status: core.GoalActive, Driver: core.GoalKept}})
	if m.running = false; !m.needsPolling() {
		t.Error("the terminal stops listening while the server works on the goal")
	}
	m.applyViewPermission(viewPermissionMsg{sessionID: "ses_a", goal: &core.SessionGoal{Condition: "two.txt exists", Status: core.GoalPaused, Driver: core.GoalKept}})
	if !strings.Contains(m.goalIndicator(), "paused") || m.needsPolling() {
		t.Errorf("after a pause: %q", m.goalIndicator())
	}

	// Who opens it later leaves the goal to the server.
	m.mainRemote = d.goal("ses_a")
	if m.offerGoal() != nil {
		t.Error("the terminal offers to drive a goal that the server drives")
	}
	// An older server cannot: the terminal does it.
	m.running = false
	if m.applyGoalKept(goalKeptMsg{session: "ses_a", goal: core.SessionGoal{Condition: "x"}, err: context.Canceled}); m.goal == nil || m.goal.cond != "x" {
		t.Errorf("%+v", m.goal)
	}
}
