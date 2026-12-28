package runtime_test

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/hooks"
)

// A Stop hook can give the agent one more instruction, and "continue": false
// ends the turn even when another hook objects.
func TestStopHookSays(t *testing.T) {
	n := 0
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Stop: func(hooks.Request) hooks.Outcome {
		if n++; n == 1 {
			return hooks.Outcome{Context: []string{"run the tests"}}
		}
		return hooks.Outcome{}
	}}}
	tr := stopRun(t, h, done(), done())
	if len(tr.script.requests) < 2 {
		t.Fatalf("%d requests: the context did not keep the agent at work", len(tr.script.requests))
	}
	if got := lastUser(tr.script.requests[1]); !strings.Contains(got, "run the tests") || strings.Contains(got, "not finished") {
		t.Fatalf("the model heard %q", got)
	}
	h = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Stop: says(hooks.Outcome{Decision: hooks.Block, Reason: "again", Stop: true, StopReason: "budget"})}}
	if tr = stopRun(t, h, done(), done()); len(tr.script.requests) != 1 || !tr.hasEvent("task.completed") {
		t.Fatalf("%d requests, want 1", len(tr.script.requests))
	}
}
