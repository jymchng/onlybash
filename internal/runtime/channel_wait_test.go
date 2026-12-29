package runtime_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A channel's message that comes while a run waits for its agents is shown to
// the person and read by the model, both once, before the agent is through.
func TestChannelMessageDuringTheWaitForAgents(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "task", map[string]any{"agent_id": "counter", "input": "count", "description": "Count lines"})),
		textTurn("asked a subagent", model.Usage{}),
		textTurn("it is green", model.Usage{}),
		textTurn("main.go has 2 lines", model.Usage{}),
	)
	run.cfg.Shells = runtime.NewShells()
	run.cfg.Task.Metadata = map[string]string{"await_background_agents": "true"}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	asked := func(n int) {
		for ctx.Err() == nil {
			run.script.mu.Lock()
			got := len(run.script.requests)
			run.script.mu.Unlock()
			if got >= n {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	run.engine.SetDelegator(delegatorFunc(func(context.Context, string, string) (string, error) {
		asked(3) // the model has the message, so the wait ended for it and not for this agent
		return "2 lines", nil
	}))
	go func() {
		asked(2)
		time.Sleep(50 * time.Millisecond) // the run waits now
		run.cfg.Shells.NotifyWake(run.cfg.Session.ID, "<channel source=\"chat\">\nis it green?\n</channel>", core.ChannelNotice("chat", nil, "is it green?"))
	}()
	var shown []any
	run.cfg.Events = func(ev core.Event) {
		if ev.Type == "channel.message" {
			shown = append(shown, ev.Data["text"])
		}
	}
	res, err := run.engine.Run(ctx, run.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "main.go has 2 lines" || len(run.script.requests) != 4 {
		t.Fatalf("%q after %d requests", res.Output, len(run.script.requests))
	}
	if len(shown) != 1 || shown[0] != "← chat: is it green?" {
		t.Errorf("shown: %q", shown)
	}
	for i, want := range []int{0, 0, 1, 1} {
		n := 0
		for _, m := range run.script.requests[i].Messages {
			n += strings.Count(m.Content, "is it green?")
		}
		if n != want {
			t.Errorf("request %d has the message %d times, want %d", i+1, n, want)
		}
	}
}
