package runtime_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// The goal of an onlybash -p run keeps the run going until a check ends it.
func TestGoalOfARun(t *testing.T) {
	say := func(text string) *model.Response { return textTurn(text, model.Usage{InputTokens: 1, OutputTokens: 1}) }
	missing, met := say(`{"met": false, "reason": "no test ran"}`), say(`{"met": true, "reason": "tests pass"}`)
	goalRun := func(h *fakeHooks, turns ...*model.Response) (*testRun, string, error) {
		tr := newTestRun(t, turns...)
		if h != nil {
			tr.cfg.Hooks = h
		}
		tr.cfg.Task.Metadata = map[string]string{core.MetaGoal: "the tests pass"}
		res, err := tr.engine.Run(context.Background(), tr.cfg)
		if err != nil {
			return tr, "", err
		}
		return tr, res.Output, nil
	}

	tr, out, err := goalRun(nil, say("first"), missing, say("second"), met)
	if err != nil || out != "second" || len(tr.script.requests) != 4 || !tr.hasEvent("task.completed") {
		t.Fatalf("%q %v, %d requests", out, err, len(tr.script.requests))
	}
	if check := lastUser(tr.script.requests[1]); !strings.Contains(check, "Goal: the tests pass\n") || !strings.Contains(check, "turns: 1") || !strings.Contains(check, "first") {
		t.Errorf("the check read %q", check)
	}
	if got := lastUser(tr.script.requests[2]); !strings.Contains(got, "no test ran") || core.PersonsWords(got) != "/goal the tests pass" {
		t.Errorf("the model heard %q", got)
	}

	// What can never be met ends the goal, and so do checks nobody can read.
	if tr, out, err = goalRun(nil, say("first"), say(`{"met": false, "impossible": true, "reason": "there are no tests"}`)); err != nil || out != "first" || len(tr.script.requests) != 2 {
		t.Errorf("%q %v, %d requests", out, err, len(tr.script.requests))
	}
	if tr, _, err = goalRun(nil, say("1"), say("?"), say("2"), say("?"), say("3"), say("?"), say("4")); err == nil || !strings.Contains(err.Error(), "3 times in a row") || !tr.hasEvent("task.failed") {
		t.Errorf("%v", err)
	}
	// Eight answers in a row that only talk end it, as with a Stop hook.
	t.Setenv("ONLYBASH_STOP_HOOK_BLOCK_CAP", "2")
	if tr, out, err = goalRun(nil, say("1"), missing, say("2"), missing, say("3"), missing, say("4")); err != nil || out != "3" || len(tr.script.requests) != 6 {
		t.Errorf("%q %v, %d requests", out, err, len(tr.script.requests))
	}
	// A Stop hook goes first, and its "continue": false ends the run unchecked.
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Stop: says(hooks.Outcome{Stop: true, StopReason: "enough"})}}
	if tr, out, err = goalRun(h, say("first"), missing); err != nil || out != "first" || len(tr.script.requests) != 1 {
		t.Errorf("%q %v, %d requests", out, err, len(tr.script.requests))
	}
}

// The check waits for background agents: asked before, it would only make the
// model start more of them.
func TestGoalWaitsForAgents(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "task", map[string]any{"agent_id": "counter", "input": "count", "description": "Count lines"})),
		textTurn("asked a subagent", model.Usage{}),
		textTurn("main.go has 2 lines", model.Usage{}),
		textTurn(`{"met": true, "reason": "counted"}`, model.Usage{}),
	)
	run.cfg.Shells = runtime.NewShells()
	run.cfg.Task.Metadata = map[string]string{"await_background_agents": "true", core.MetaGoal: "the lines are counted"}
	run.engine.SetDelegator(delegatorFunc(func(context.Context, string, string) (string, error) {
		time.Sleep(300 * time.Millisecond)
		return "2 lines", nil
	}))
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil || res.Output != "main.go has 2 lines" || len(run.script.requests) != 4 {
		t.Fatalf("%+v %v, %d requests", res, err, len(run.script.requests))
	}
	if check := lastUser(run.script.requests[3]); !strings.Contains(check, "Goal: the lines are counted\n") || !strings.Contains(check, "main.go has 2 lines") {
		t.Errorf("the check read %q", check)
	}
}
