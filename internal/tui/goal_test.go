package tui

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func TestGoalFlow(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.goalCommand("")
	if v := m.View(); !strings.Contains(v, "Goal") || !strings.Contains(v, "No goal set") || !strings.Contains(v, "/goal <condition> to set one") {
		t.Fatalf("empty sheet:\n%s", v)
	}
	m = pressKeys(t, m, kEsc)
	m.running = true // the set keeps the running turn
	m.goalCommand("tests pass")
	h := strings.Join(m.history, "")
	if !strings.Contains(h, "❯ /goal tests pass") || !strings.Contains(h, "⎿  Goal set: tests pass") {
		t.Fatalf("set:\n%s", h)
	}
	if v := m.View(); !strings.Contains(v, "◎ /goal active (") {
		t.Fatalf("indicator:\n%s", v)
	}
	// Not met: the reason goes back and a turn starts.
	m.running = false
	m.sessionID = "ses_1"
	m.goal.turns = 1
	cmd := m.applyGoalCheck(goalCheckedMsg{res: &client.GoalCheck{Met: false, Reason: "No test run is shown."}})
	if cmd == nil || !m.running || !strings.Contains(strings.Join(m.history, ""), "◎ Goal not met yet: No test run is shown.") {
		t.Fatal("not-met path")
	}
	m.running = false
	m.goal.turns = 2
	m.applyGoalCheck(goalCheckedMsg{res: &client.GoalCheck{Met: true, Reason: "ok", Tokens: 300}})
	if m.goal != nil || !strings.Contains(strings.Join(m.history, ""), "✔ Goal achieved (") || !strings.Contains(strings.Join(m.history, ""), "· 2 turns · 300 tokens)") {
		t.Fatalf("met:\n%s", strings.Join(m.history, ""))
	}
	m.goalCommand("clear")
	if !strings.Contains(strings.Join(m.history, ""), "⎿  No goal set") {
		t.Fatal("clear")
	}
	if goalContinue("x", "y.") != "Goal check: «x» is not met yet: y. Keep working toward it and stop when it is met." {
		t.Fatal(goalContinue("x", "y."))
	}
}

func TestSettingsSheet(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.openInfo("Status")
	v := m.View()
	for _, w := range []string{"Settings", "Status", "Config", "Usage", "Stats", "Version:", "Session kind:", "interactive", "MCP servers:", "←/→ to switch · esc to close"} {
		if !strings.Contains(v, w) {
			t.Fatalf("missing %q:\n%s", w, v)
		}
	}
	m = pressKeys(t, m, kRight)
	if v := m.View(); !strings.Contains(v, "Max output tokens:") || !strings.Contains(v, "onlybash config set") {
		t.Fatalf("config:\n%s", v)
	}
	m = pressKeys(t, m, kRight)
	if v := m.View(); !strings.Contains(v, "Context window") || !strings.Contains(v, "Estimated cost:") {
		t.Fatalf("usage:\n%s", v)
	}
	m = pressKeys(t, m, kEsc)
	if m.info != nil {
		t.Fatal("esc")
	}
}

func TestGoalTerminalFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  tea.Msg
	}{
		{"quota", eventMsg{ev: &core.Event{Type: "task.failed", Data: map[string]any{"error": "HTTP 429 usage_limit_reached"}}}},
		{"model limit", eventMsg{ev: &core.Event{Type: "task.failed", Data: map[string]any{"error": "HTTP 429 rate_limit_exceeded"}}}},
		{"cancelled", eventMsg{ev: &core.Event{Type: "task.cancelled"}}},
		{"submit", turnErrMsg{err: errors.New("unavailable")}},
		{"disconnected", streamEndMsg{err: io.EOF}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newModel(plainOpts())
			m.width, m.height = 65, 30
			m.goalCommand("study this repo")
			m = update(t, m, tc.msg)
			if tc.name == "disconnected" {
				// A dropped stream reconnects first; the goal pauses when
				// reconnection gives up.
				m = update(t, m, streamReconnectFailedMsg{err: io.EOF}, streamReconnectFailedMsg{err: io.EOF}, streamReconnectFailedMsg{err: io.EOF})
			}
			hint := "Send a message to resume"
			if tc.name == "quota" {
				hint = "Check provider limits or use /model"
				if !strings.Contains(m.View(), "∷ Goal paused · provider quota exhausted") || strings.Contains(m.View(), "Resend your message") {
					t.Fatal(m.View())
				}
			}
			if tc.name == "model limit" {
				hint = "Resend your message to try again"
				if !strings.Contains(m.View(), "∷ Goal paused · the request was rate limited") {
					t.Fatal(m.View())
				}
			}
			if v := m.View(); !strings.Contains(v, "❯ /goal study this repo\n  ⎿  Goal set: study this repo") || !strings.Contains(v, "◎ /goal paused") || !strings.Contains(v, hint) || strings.Contains(v, "/goal active") {
				t.Fatal(v)
			}
			if cmd := m.applyGoalCheck(goalCheckedMsg{goal: m.goal, turn: m.turn, res: &client.GoalCheck{Met: true}}); cmd != nil || m.goal == nil {
				t.Fatal("late check changed paused goal")
			}
		})
	}
}

func TestGoalStatusDuringTurn(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 65, 30
	m.goalCommand("study this repo")
	m = update(t, m, keyMsg("/goal"), keyMsg("enter"), keyMsg("enter"))
	if !m.running || m.info == nil || len(m.queued) > 0 || !strings.Contains(m.View(), "Goal active") {
		t.Fatal(m.View())
	}
}

func TestGoalConfirmationWrap(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 30, 30
	m.goalCommand("please use subagents to study this repo")
	view := m.View()
	if !strings.Contains(view, "  ⎿  Goal set: please use\n     subagents to study this\n     repo") || strings.Contains(view, defaultPlaceholder) {
		t.Fatal(view)
	}
}

// While background agents still work, the end of a turn does not run the
// goal check (which would start another turn and more agents); once they
// are done it does.
func TestGoalWaitsForBackgroundAgents(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.sessionID = "ses_1"
	m.opts.Client = client.New("http://127.0.0.1:1")
	m.goal = &goalState{cond: "study the repo", set: time.Now()}
	m.subagents = []subagentEntry{{TaskID: "tsk_a", Name: "survey", Background: true, State: core.TaskRunning}}
	if cmd := m.afterTurnGoal(nil); cmd != nil || m.goal.checking {
		t.Fatal("checked the goal while an agent was working")
	}
	m.subagents[0].State = core.TaskCompleted
	if cmd := m.afterTurnGoal(nil); cmd == nil || !m.goal.checking {
		t.Fatal("no check once the agents were done")
	}
}

func TestGoalFailureLimitClassification(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		message string
		quota   bool
		rate    bool
	}{
		{"HTTP 429 usage_limit_reached", true, false},
		{"HTTP 429 insufficient_quota", true, false},
		{"USAGE_LIMIT_REACHED", true, false},
		{"Insufficient_Quota", true, false},
		{"rate_limit_exceeded insufficient_quota", true, false},
		{"HTTP 429", false, true},
		{"status 429", false, true},
		{"RATE_LIMIT_EXCEEDED", false, true},
		{"task tsk_429 failed after 429 tokens", false, false},
		{"HTTP 4290", false, false},
		{"not_usage_limit_reached", false, false},
		{"unavailable", false, false},
	} {
		t.Run(tc.message, func(t *testing.T) {
			m := newModel(plainOpts())
			m.width = 120
			m.goal = &goalState{checking: true, rateLimited: true, quotaExhausted: true}
			m.pauseGoalAfterFailure(tc.message)
			if !m.goal.paused || m.goal.checking || m.goal.quotaExhausted != tc.quota || m.goal.rateLimited != tc.rate {
				t.Fatalf("unexpected goal state: %+v", m.goal)
			}
			out := strings.Join(m.history, "")
			if strings.Contains(out, "quota exhausted") != tc.quota || strings.Contains(out, "request was rate limited") != tc.rate {
				t.Fatalf("wrong limit explanation: %q", out)
			}
			if tc.quota {
				if strings.Contains(out, "retry") || strings.Contains(out, "interrupted") || !strings.Contains(out, "/model") {
					t.Fatalf("misleading quota guidance: %q", out)
				}
				tab := strings.Join(m.goalTab(120), " ")
				if !strings.Contains(tab, "wait for reset") || strings.Contains(tab, "Send a message to resume") {
					t.Fatalf("misleading quota goal sheet: %q", tab)
				}
			}
		})
	}
}

func TestLimitFailureFeedbackWithoutGoal(t *testing.T) {
	t.Parallel()
	for _, message := range []string{"HTTP 429 usage_limit_reached", "insufficient_quota", "HTTP 429 rate_limit_exceeded"} {
		for _, submit := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/submit=%t", message, submit), func(t *testing.T) {
				m := newModel(plainOpts())
				m.width, m.height = 120, 40
				m.running = true
				var msg tea.Msg = eventMsg{ev: &core.Event{Type: "task.failed", Data: map[string]any{"error": message}}}
				if submit {
					msg = turnErrMsg{err: errors.New(message)}
				}
				m = update(t, m, msg)
				out := strings.Join(strings.Fields(m.View()), " ")
				if !strings.Contains(out, message) || !strings.Contains(out, "/model") || strings.Contains(out, "Goal paused") || m.goal != nil || m.running {
					t.Fatalf("missing error/actionable no-goal explanation: %q", out)
				}
				if !strings.Contains(message, "rate_limit_exceeded") {
					for _, want := range []string{"quota exhausted", "check provider limits", "wait for reset"} {
						if !strings.Contains(out, want) {
							t.Fatalf("missing %q: %q", want, out)
						}
					}
					if strings.Contains(out, "retry") || strings.Contains(out, "Resend") {
						t.Fatalf("misleading quota retry advice: %q", out)
					}
				}
			})
		}
	}
}

// Model calls outside a turn add to the session's cost, a goal check even
// when its goal was cleared meanwhile; one without a price adds nothing.
func TestCallsOutsideTurnsAddCost(t *testing.T) {
	m := newModel(plainOpts())
	usd := 0.25
	m.goal = &goalState{cond: "x"}
	m.applyGoalCheck(goalCheckedMsg{res: &client.GoalCheck{Met: true, CostUSD: &usd}})
	m.applyGoalCheck(goalCheckedMsg{res: &client.GoalCheck{CostUSD: &usd}})
	m = update(t, m, compactDoneMsg{res: &client.CompactResult{CostUSD: &usd}})
	m = update(t, m, compactDoneMsg{res: &client.CompactResult{}})
	if m.sessCost != 0.75 {
		t.Fatalf("cost %v", m.sessCost)
	}
	before := len(m.history)
	mm, _ := m.handleEvent(&core.Event{Type: "budget.unpriced", Data: map[string]any{"model": "m1", "max_cost": 5.0}})
	if got := stripANSI(strings.Join(mm.(model).history[before:], "")); !strings.Contains(got, "$5.00 budget cannot be enforced: no price for m1") {
		t.Fatalf("line %q", got)
	}
}
