package runtime_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Card #P128: a print-mode run waits for a subagent up to the ceiling, stops it
// and ends well with the answer it has. Without a ceiling, and for a subagent's
// own waits, there is no end.
func TestTheWaitForASubagentEnds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		ceiling, parent string
		ends            bool
	}{
		"ceiling":    {"50", "", true},
		"none":       {"", "", false},
		"zero":       {"0", "", false},
		"a subagent": {"50", "tsk_parent", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := newTestRun(t,
				toolTurn(call("c1", "task", map[string]any{"agent_id": "counter", "input": "count", "description": "Count lines"})),
				textTurn("asked a subagent", model.Usage{}),
				textTurn("main.go has 2 lines", model.Usage{}),
			)
			run.cfg.Shells = runtime.NewShells()
			run.cfg.Task.ParentTaskID = c.parent
			run.cfg.Task.Metadata = map[string]string{"await_background_agents": "true", runtime.WaitCeilingKey: c.ceiling}
			stop := make(chan struct{})
			run.engine.SetDelegator(delegatorFunc(func(ctx context.Context, agentID, input string) (string, error) {
				select {
				case <-stop:
					return "", fmt.Errorf("stopped")
				case <-time.After(400 * time.Millisecond):
					return "2 lines", nil
				}
			}))
			run.cfg.StopWaiting = func(context.Context) []string { close(stop); return []string{"Count lines"} }
			var waited, end map[string]any
			run.cfg.Events = func(ev core.Event) {
				switch ev.Type {
				case "run.waited":
					waited = ev.Data
				case "task.completed":
					end = ev.Data
				}
			}
			res, err := run.engine.Run(context.Background(), run.cfg)
			if err != nil {
				t.Fatal(err)
			}
			names, _ := waited["stopped"].([]string)
			last, _ := end["stopped_background_tasks"].([]string)
			if !c.ends {
				if res.Output != "main.go has 2 lines" || waited != nil || last != nil {
					t.Fatalf("%q %v %v", res.Output, waited, last)
				}
				return
			}
			if want := []string{"Count lines"}; res.Output != "asked a subagent" || !slices.Equal(names, want) || !slices.Equal(last, want) {
				t.Fatalf("%q %v %v", res.Output, waited, last)
			}
		})
	}
}
