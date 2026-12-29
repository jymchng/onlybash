package runtime

import (
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// A stricter mode that the person chooses while a subagent works holds for the
// subagent too, and a looser one does not.
func TestStricterModeReachesSubagents(t *testing.T) {
	modes := NewModes()
	cfg := &Config{Session: &core.Session{ID: "ses_below"}, Task: &core.Task{ParentTaskID: "tsk_main"}, Modes: modes,
		Judge: &Judge{Conversation: "ses_main"}, Execution: core.ExecutionConfig{PermissionMode: core.PermAuto}}
	for _, c := range []struct{ main, want core.PermissionMode }{
		{core.PermBypass, core.PermAuto}, {core.PermPlan, core.PermPlan}, {core.PermDontAsk, core.PermDontAsk},
		{core.PermManual, core.PermManual}, {core.PermAcceptEdits, core.PermAcceptEdits}, {core.PermAuto, core.PermAuto},
	} {
		if err := modes.Set("ses_main", c.main); err != nil {
			t.Fatal(err)
		}
		if got := effectiveMode(cfg); got != c.want {
			t.Errorf("%s above: %s", c.main, got)
		}
	}
}
