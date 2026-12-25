package runtime

import (
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// With opusplan the next request goes to the other model as soon as the mode
// changes, also within a turn.
func TestPlanModelFollowsTheMode(t *testing.T) {
	cfg := &Config{Agent: &core.Agent{Model: "work"}, PlanModel: "think", Modes: NewModes(), Session: &core.Session{ID: "s"}}
	for mode, want := range map[core.PermissionMode]string{core.PermPlan: "think", core.PermAuto: "work", core.PermManual: "work"} {
		if err := cfg.Modes.Set("s", mode); err != nil {
			t.Fatal(err)
		}
		if got := agentModel(cfg); got != want {
			t.Errorf("%s: %s, want %s", mode, got, want)
		}
	}
}
