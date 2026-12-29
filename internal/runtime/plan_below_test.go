package runtime

import (
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Plan mode, turned on while a subagent works, holds for the subagent too.
func TestPlanModeReachesSubagents(t *testing.T) {
	modes := NewModes()
	cfg := &Config{Session: &core.Session{ID: "ses_below"}, Task: &core.Task{ParentTaskID: "tsk_main"}, Modes: modes,
		Judge: &Judge{Conversation: "ses_main"}, Execution: core.ExecutionConfig{PermissionMode: core.PermBypass}}
	for _, c := range []struct{ main, want core.PermissionMode }{
		{core.PermBypass, core.PermBypass}, {core.PermPlan, core.PermPlan}, {core.PermAuto, core.PermBypass},
	} {
		if err := modes.Set("ses_main", c.main); err != nil {
			t.Fatal(err)
		}
		if got := effectiveMode(cfg); got != c.want {
			t.Errorf("%s above: %s", c.main, got)
		}
	}
}
