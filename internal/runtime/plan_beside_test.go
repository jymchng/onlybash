package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Where a plan stands beside the conversation, the permission mode stays while
// the agent plans, and the answer to the plan decides about it.
func TestPlanBesideKeepsTheMode(t *testing.T) {
	for _, c := range []struct {
		from   core.PermissionMode
		answer int
		label  string
		want   []string // changes of the mode
	}{
		{core.PermAuto, 0, "Yes, and carry it out", nil},
		{core.PermAcceptEdits, 0, "Yes, and carry it out", nil},
		{core.PermAcceptEdits, 1, "Yes, and manually approve edits", []string{"manual"}},
		{core.PermManual, 1, "Yes, and auto-accept edits", []string{"acceptEdits"}},
		{core.PermAcceptEdits, 2, "No, keep planning", nil},
	} {
		tr := newTestRun(t,
			toolTurn(call("c1", "enter_plan_mode", map[string]any{})),
			toolTurn(call("c2", "exit_plan_mode", map[string]any{"plan": "1. touch"})),
			textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}),
		)
		tr.cfg.Execution.PermissionMode = c.from
		tr.cfg.Session, tr.cfg.Modes = &core.Session{ID: "ses_plan"}, runtime.NewModes()
		tr.cfg.Task = &core.Task{ID: "tsk_p", Metadata: map[string]string{runtime.PlanBesideKey: "true", runtime.PlanAskedKey: "true"}}
		var modes []string
		tr.cfg.Events = func(ev core.Event) {
			if ev.Type == "permission.mode" {
				modes = append(modes, ev.Data["mode"].(string))
			}
		}
		label := ""
		tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			label = qs[0].Options[c.answer].Label
			return map[string]string{qs[0].Question: label}, nil
		}
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if label != c.label || strings.Join(modes, " ") != strings.Join(c.want, " ") {
			t.Errorf("%s: answered %q, the mode went to %v; want %q, %v", c.from, label, modes, c.label, c.want)
		}
		first := tr.script.requests[0].Messages
		if got := first[len(first)-1].Content; !strings.Contains(got, "wants a plan for this first") {
			t.Errorf("%s: the prompt was %q", c.from, got)
		}
		if yes := c.answer < 2; yes != (len(tr.script.requests) == 3) {
			t.Errorf("%s: %d requests after %q", c.from, len(tr.script.requests), label)
		}
	}
}

// Without the client's word nothing has changed: no plan outside plan mode.
func TestNoPlanOutsidePlanMode(t *testing.T) {
	tr := newTestRun(t, toolTurn(call("c1", "exit_plan_mode", map[string]any{"plan": "1. touch"})), textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}))
	tr.cfg.Execution.PermissionMode = core.PermAcceptEdits
	tr.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
		t.Error("asked")
		return nil, nil
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if res := toolResults(tr.script.requests[1]); !strings.Contains(res[0], "plan mode is not on") {
		t.Errorf("told %v", res)
	}
}
