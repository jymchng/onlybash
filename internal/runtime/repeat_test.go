package runtime_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func rawCall(id, name, args string) model.ToolCall {
	return model.ToolCall{ID: id, Name: name, Arguments: args}
}

// notices runs the turns and returns, per result, the count it was marked
// with (0: none).
func notices(t *testing.T, at []int, setup func(*testRun), turns ...*model.Response) []int {
	t.Helper()
	run := newTestRun(t, append(turns, textTurn("done", model.Usage{}))...)
	run.cfg.RepeatNotice = at
	if setup != nil {
		setup(run)
	}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	var out []int
	events := 0
	for _, r := range toolResults(run.script.requests[len(run.script.requests)-1]) {
		n := 0
		if i := strings.Index(r, `"repeat_notice":"`); i >= 0 {
			if _, err := fmt.Sscanf(r[i:], `"repeat_notice":"identical call %d in a row"}`, &n); err != nil {
				t.Fatalf("result %s: %v", r, err)
			}
			events++
		}
		out = append(out, n)
	}
	if got := countEvents(run, "tool.repeated"); got != events {
		t.Errorf("%d tool.repeated events for %d notices", got, events)
	}
	return out
}

func TestRepeatNotice(t *testing.T) {
	t.Parallel()
	ls := func(id string) model.ToolCall { return rawCall(id, "bash", `{"command":"ls","timeout":5}`) }
	swapped := func(id string) model.ToolCall { return rawCall(id, "bash", `{ "timeout": 5, "command": "ls" }`) }
	other := func(id string) model.ToolCall { return rawCall(id, "bash", `{"command":"pwd"}`) }
	poll := func(id string) model.ToolCall { return rawCall(id, "shell_output", `{"shell_id":"nope"}`) }
	shells := func(r *testRun) {
		s := runtime.NewShells()
		t.Cleanup(s.Close)
		r.cfg.Shells = s
	}
	for _, c := range []struct {
		name  string
		at    []int
		setup func(*testRun)
		turns []*model.Response
		want  []int
	}{
		{"across turns, any key order", []int{2, 3}, nil,
			[]*model.Response{toolTurn(ls("a")), toolTurn(swapped("b")), toolTurn(ls("c")), toolTurn(ls("d"))}, []int{0, 2, 3, 0}},
		{"in a parallel group", []int{2, 3}, nil,
			[]*model.Response{toolTurn(ls("a"), ls("b"), ls("c"))}, []int{0, 2, 3}},
		{"another call resets", []int{2}, nil,
			[]*model.Response{toolTurn(ls("a")), toolTurn(other("b")), toolTurn(ls("c")), toolTurn(ls("d"))}, []int{0, 0, 0, 2}},
		{"polling neither counts nor resets", []int{2}, shells,
			[]*model.Response{toolTurn(poll("a"), poll("b")), toolTurn(ls("c")), toolTurn(poll("d")), toolTurn(ls("e"))}, []int{0, 0, 0, 0, 2}},
		{"off by default", nil, nil,
			[]*model.Response{toolTurn(ls("a"), ls("b"), ls("c"))}, []int{0, 0, 0}},
		{"a user message resets", []int{2}, func(r *testRun) {
			shells(r)
			r.script.onCall = func(n int) {
				if n == 0 {
					r.cfg.Shells.PostUserMessage("ses_test", runtime.UserMessage{ID: "m", Text: "again please"})
				}
			}
		}, []*model.Response{toolTurn(ls("a")), toolTurn(ls("b")), toolTurn(ls("c"))}, []int{0, 0, 2}},
	} {
		if got := notices(t, c.at, c.setup, c.turns...); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
