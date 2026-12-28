package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// The plan as the person saved it is the one the model carries out, or gets
// their words about; and "clear context" ends the turn without another request.
func TestEditedPlan(t *testing.T) {
	const own, saved = "1. edit a.txt", "1. edit b.txt"
	for name, c := range map[string]struct {
		answer, plan, clear string
		requests            int
		mode                core.PermissionMode
		told                bool
	}{
		"changed":          {"Yes, and auto-accept edits", saved, "", 2, core.PermAcceptEdits, true},
		"changed, by hand": {"Yes, and manually approve edits", saved, "", 2, core.PermManual, true},
		"the same":         {"Yes, and auto-accept edits", own, "", 2, core.PermAcceptEdits, false},
		"feedback":         {"add tests", saved, "", 2, core.PermPlan, true},
		"cleared":          {"Yes, and auto-accept edits", saved, "true", 1, core.PermAcceptEdits, true},
	} {
		t.Run(name, func(t *testing.T) {
			tr := newTestRun(t,
				toolTurn(call("c1", "exit_plan_mode", map[string]any{"plan": own})),
				textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}))
			tr.cfg.Execution.PermissionMode = core.PermPlan
			tr.cfg.Session = &core.Session{ID: "ses_plan"}
			tr.cfg.Modes = runtime.NewModes()
			tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
				out := map[string]string{qs[0].Question: c.answer, core.PlanAnswer: c.plan}
				if c.clear != "" {
					out[core.PlanClearAnswer] = c.clear
				}
				return out, nil
			}
			res, err := tr.engine.Run(context.Background(), tr.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if n := len(tr.script.requests); n != c.requests {
				t.Errorf("%d requests, want %d", n, c.requests)
			}
			if c.clear != "" && strings.Contains(res.Output, "declined") {
				t.Errorf("output %q", res.Output)
			}
			saidPlan := false
			tk := runtime.NewTranscript(tr.cfg.TranscriptPath)
			if err := tk.Load(); err != nil {
				t.Fatal(err)
			}
			for _, e := range tk.Entries() {
				saidPlan = saidPlan || e.Role == model.RoleTool && strings.Contains(e.Content, saved)
			}
			if saidPlan != c.told {
				t.Errorf("the model was told of the change: %v", saidPlan)
			}
			if mode, _ := tr.cfg.Modes.Get("ses_plan"); c.mode != core.PermPlan && mode != c.mode {
				t.Errorf("mode %q", mode)
			}
		})
	}
}
