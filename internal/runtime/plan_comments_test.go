package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Comments on lines reach the model with every answer to a plan; with "No"
// they are its next step and do not end the turn.
func TestPlanComments(t *testing.T) {
	comments := core.PlanCommentsText([]core.PlanComment{{Line: 2, Quote: "2. test it", Text: "with the race detector"}, {Line: 3, Text: " "}})
	if want := `- Line 2 ("2. test it"): with the race detector`; comments != want {
		t.Fatalf("%q", comments)
	}
	for _, c := range []struct {
		answer, told string
		mode         core.PermissionMode
	}{
		{"No, keep planning", "present it again", core.PermPlan},
		{"smaller steps", "Their feedback: smaller steps", core.PermPlan},
		{"Yes, and manually approve edits", "Carry out the plan now.", core.PermManual},
		{"Yes, and auto-accept edits", "Carry out the plan now.", core.PermAcceptEdits},
	} {
		tr := newTestRun(t, toolTurn(call("c1", "exit_plan_mode", map[string]any{"plan": "1. edit\n2. test it"})), textTurn("done", model.Usage{}))
		tr.cfg.Prompt = strings.Repeat("plan the till ", 1000)
		tr.cfg.Execution.PermissionMode = core.PermPlan
		tr.cfg.Session = &core.Session{ID: "ses_plan"}
		tr.cfg.Modes = runtime.NewModes()
		tr.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			return map[string]string{qs[0].Question: c.answer, core.PlanCommentsAnswer: comments}, nil
		}
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if n := len(tr.script.requests); n != 2 {
			t.Errorf("%s: %d requests", c.answer, n)
		}
		if mode, _ := tr.cfg.Modes.Get("ses_plan"); c.mode != core.PermPlan && mode != c.mode {
			t.Errorf("%s: mode %q", c.answer, mode)
		}
		tk := runtime.NewTranscript(tr.cfg.TranscriptPath)
		if err := tk.Load(); err != nil {
			t.Fatal(err)
		}
		told := ""
		for _, e := range tk.Entries() {
			if e.Role == model.RoleTool {
				told += e.Content
			}
		}
		if !strings.Contains(told, "with the race detector") || !strings.Contains(told, c.told) {
			t.Errorf("%s: the model read %s", c.answer, told)
		}
		if !strings.HasPrefix(c.answer, "Yes") {
			continue
		}
		// They change the plan, so they stay with it.
		short, _, err := compactWith(t, tk.Entries(), runtime.CompactOptions{Trigger: runtime.CompactManual}, summaryReply)
		if err != nil {
			t.Fatal(err)
		}
		if got := short.Entries()[0].Content; !strings.Contains(got, "2. test it\n\nThe user's comments on lines of the plan:\n"+comments+"\n</approved-plan>") {
			t.Errorf("after a summary: %s", got)
		}
	}
}
