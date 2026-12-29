package runtime_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// A print-mode run waits for a command that it started in the background and
// answers again with its outcome; a run in the terminal and a scheduled one end.
func TestPrintWaitsForItsCommands(t *testing.T) {
	for name, c := range map[string]struct {
		meta  map[string]string
		waits bool
	}{
		"print mode":  {map[string]string{"await_background_agents": "true"}, true},
		"a schedule":  {map[string]string{"await_background_agents": "true", core.MetaSchedule: "sch_1"}, false},
		"interactive": {map[string]string{"interactive": "true"}, false},
	} {
		run := newTestRun(t,
			toolTurn(call("c1", "bash", map[string]any{"command": "sleep 1; echo built", "run_in_background": true})),
			textTurn("it builds", model.Usage{}),
			textTurn("it is built", model.Usage{}),
		)
		shells := runtime.NewShells()
		run.cfg.Shells, run.cfg.Task.Metadata = shells, c.meta
		run.cfg.Session, run.cfg.Executor = &core.Session{ID: "ses_bg"}, sandbox.NewLocal(sandbox.Policy{Workspace: run.workdir, Inherit: true})
		res, err := run.engine.Run(context.Background(), run.cfg)
		if err != nil {
			t.Fatal(err)
		}
		want := "it builds"
		if c.waits {
			want = "it is built"
		}
		if res.Output != want || (shells.Running("ses_bg") == 0) != c.waits {
			t.Errorf("%s: answer %q, %d commands left", name, res.Output, shells.Running("ses_bg"))
		}
		if c.waits && len(run.script.requests) == 3 {
			last := run.script.requests[2].Messages
			if got := last[len(last)-1].Content; !strings.Contains(got, "completed (exit code 0)") {
				t.Errorf("told %q", got)
			}
		}
		for _, s := range shells.List("ses_bg") {
			shells.Kill(s.ID)
		}
	}
}

// At the end of the budget the commands are stopped, not waited for.
func TestTheBudgetStopsCommands(t *testing.T) {
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "sleep 60", "run_in_background": true})),
		textTurn("never asked", model.Usage{}),
	)
	shells := runtime.NewShells()
	run.cfg.Shells, run.cfg.Task.Metadata = shells, map[string]string{"await_background_agents": "true"}
	run.cfg.Session, run.cfg.Execution.MaxTurns = &core.Session{ID: "ses_bg"}, 1
	run.cfg.Executor = sandbox.NewLocal(sandbox.Policy{Workspace: run.workdir, Inherit: true})
	start := time.Now()
	if _, err := run.engine.Run(context.Background(), run.cfg); err == nil {
		t.Fatal("no end of the budget")
	}
	for end := time.Now().Add(10 * time.Second); shells.Running("ses_bg") > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the command still runs")
		}
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("it took %v", d)
	}
}
