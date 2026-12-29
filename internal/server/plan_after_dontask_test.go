package server

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Card #487: the first prompt in plan mode says that the terminal was in
// dontAsk mode before; the daemon had no mode to compare with.
func TestTheFirstTurnSaysPlanAfterDontAsk(t *testing.T) {
	w := newWakeHarness(t, okProvider)
	for flag, want := range map[string]bool{"true": true, "": false} {
		s := &core.Session{ID: "ses_plan" + flag}
		task := &core.Task{Metadata: map[string]string{runtime.DontAskPlanKey: flag}, Execution: core.ExecutionConfig{PermissionMode: core.PermPlan}}
		w.srv.executor.adoptTurnMode(context.Background(), task, s)
		if got := w.srv.modes.NeverAsked(s.ID); got != want {
			t.Errorf("%q: %v", flag, got)
		}
	}
}
