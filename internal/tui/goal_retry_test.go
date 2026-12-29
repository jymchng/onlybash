package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func failedTurn(m *model, failure string) {
	m.running, m.taskID = true, "tsk_1"
	m.handleEvent(&core.Event{Type: "task.failed", TaskID: "tsk_1", Data: map[string]any{"error": "acme has a problem of its own (HTTP 529).", "failure": failure}})
}

// A goal goes on by itself after the provider failed for a while, three times.
func TestGoalTriesAgain(t *testing.T) {
	d, c := newGoalDaemon(t)
	m := goalModel(c, false)
	m.sessionID = "ses_a"
	m.goal = &goalState{cond: "two.txt exists", set: time.Now()}
	for i, wait := range goalWaits {
		failedTurn(&m, "server_error")
		if left := time.Until(m.goal.retryAt); m.goal.paused || left > wait || left < wait-5*time.Second {
			t.Fatalf("try %d: %+v", i, m.goal)
		}
		if !strings.Contains(m.goalIndicator(), "/goal waits · tries again at") {
			t.Fatalf("indicator %q", m.goalIndicator())
		}
		msg := goalRetryMsg{goal: m.goal, turn: m.turn, at: m.goal.retryAt}
		if m.applyGoalRetry(msg); m.running {
			t.Fatal("it did not wait")
		}
		m.goal.retryAt = time.Now()
		msg.at = m.goal.retryAt
		cmd := m.applyGoalRetry(msg)
		if !m.running {
			t.Fatal("it did not go on")
		}
		_ = cmd
	}
	failedTurn(&m, "server_error")
	if !m.goal.paused || !strings.Contains(strings.Join(m.history, ""), "Goal paused · send a message to go on") {
		t.Fatalf("after the last try: %+v\n%s", m.goal, strings.Join(m.history, ""))
	}
	_ = d
}

// What only a person can mend pauses the goal at once.
func TestGoalPausesWhenTheKeyIsRefused(t *testing.T) {
	m := goalModel(nil, false)
	m.goal = &goalState{cond: "x", set: time.Now()}
	failedTurn(&m, "authentication_failed")
	if !m.goal.paused || !strings.Contains(strings.Join(m.history, ""), "Goal paused · send a message to go on") {
		t.Fatalf("%+v\n%s", m.goal, strings.Join(m.history, ""))
	}
}

// Esc during the wait pauses, and a check that found no provider is tried again.
func TestGoalCheckTriesAgain(t *testing.T) {
	m := goalModel(nil, false)
	m.goal = &goalState{cond: "x", set: time.Now(), checking: true}
	away := &client.APIError{Status: 502, Code: core.CodeProviderAway, Message: "down"}
	if cmd := m.applyGoalCheck(goalCheckedMsg{goal: m.goal, turn: m.turn, err: away}); cmd == nil || m.goal.paused || !m.goalRetries() {
		t.Fatalf("%+v", m.goal)
	}
	if !m.leaveGoalRetry() || !m.goal.paused || m.goalRetries() {
		t.Fatalf("esc: %+v", m.goal)
	}
	m.goal = &goalState{cond: "x", set: time.Now(), checking: true}
	if m.applyGoalCheck(goalCheckedMsg{goal: m.goal, turn: m.turn, err: errors.New("no key")}); !m.goal.paused {
		t.Fatal("not paused")
	}
}

// A goal whose terminal was killed stays "active" on the session, and nobody
// drove it any more.
func TestGoalIsTakenOverWhenItsTerminalIsGone(t *testing.T) {
	stored := &core.SessionGoal{Condition: "two.txt exists", Status: core.GoalActive, Driver: "tui_gone", Turns: 7, SetAt: time.Now().Add(-9 * time.Hour)}
	open := func() model {
		m := goalModel(nil, false)
		m.sessionID, m.notes = "ses_a", &client.NotificationStream{}
		m.applyRemoteGoal(goalRemoteMsg{session: "ses_a", goal: stored})
		return m
	}
	msg := takeGoalMsg{"ses_a", stored.Condition}
	m := open()
	m.others = 1
	if m.takeGoal(msg); m.goal != nil {
		t.Fatal("taken from a terminal that is still there")
	}
	m = open()
	if m.takeGoal(msg); m.goal == nil || !m.goal.paused || m.goal.turns != 0 || m.mainRemote != nil {
		t.Fatalf("not taken: %+v", m.goal)
	}
	if h := strings.Join(m.history, ""); !strings.Contains(h, "This conversation has a goal: two.txt exists") {
		t.Fatal(h)
	}
}
