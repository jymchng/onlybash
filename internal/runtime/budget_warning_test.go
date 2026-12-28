package runtime_test

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// Card #464, issue #48: the limits on tokens and time end a turn as the one
// on dollars does, so they are announced as well, once each.
func TestBudgetWarningOfTokensAndTime(t *testing.T) {
	t.Parallel()
	var turns []*model.Response
	for i := range 4 {
		turns = append(turns, toolTurn(call(fmt.Sprint("c", i), "transcript", map[string]any{"action": "append", "content": "note"}))) // 120 tokens
	}
	run := newTestRun(t, append(turns, textTurn("done", model.Usage{InputTokens: 5}))...)
	run.cfg.Execution.MaxTokens = 590
	run.cfg.Execution.MaxRuntimeSec = 1000
	start, asked := time.Now(), new(atomic.Int32)
	run.cfg.Clock = func() time.Time {
		if asked.Add(1) > 2 { // twice as the run begins: its time and its stopwatch
			return start.Add(850 * time.Second)
		}
		return start
	}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ev := range run.events {
		if ev.Type != "budget.warning" {
			continue
		}
		if tokens := ev.Data["used_tokens"]; tokens != nil {
			got = append(got, fmt.Sprintf("%v of %v tokens", tokens, ev.Data["max_tokens"]))
		} else {
			got = append(got, fmt.Sprintf("%v s", ev.Data["max_runtime"]))
		}
	}
	if want := []string{"1000 s", "480 of 590 tokens"}; !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
}
