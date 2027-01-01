package runtime

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// A mode that is lent to a run is not the session's and is never stored.
func TestLentMode(t *testing.T) {
	m, stored := NewModes(), ""
	m.Save = func(_ context.Context, _ string, mode core.PermissionMode, _ bool) error {
		stored += string(mode) + " "
		return nil
	}
	is := func(what string, now, own core.PermissionMode) {
		t.Helper()
		a, _ := m.Get("s")
		if b, _ := m.Own("s"); a != now || b != own {
			t.Errorf("%s: %s, its own %s; want %s and %s", what, a, b, now, own)
		}
	}
	if err := m.Set("s", core.PermManual); err != nil {
		t.Fatal(err)
	}
	back := m.Lend("s", core.PermBypass)
	is("lent", core.PermBypass, core.PermManual)
	// The run plans and goes on as before: that stays its own.
	m.planned("s", core.PermBypass)
	_ = m.SetInRun("s", core.PermPlan)
	is("the run plans", core.PermPlan, core.PermManual)
	if was := m.wasBeforePlan("s"); was != core.PermBypass {
		t.Errorf("before the plan: %s", was)
	}
	_ = m.SetInRun("s", core.PermBypass)
	back()
	is("given back", core.PermManual, core.PermManual)
	if was := m.wasBeforePlan("s"); was != "" {
		t.Errorf("the run's plan is left: %s", was)
	}
	if stored != "manual " {
		t.Errorf("stored: %s", stored)
	}

	// What the person chooses meanwhile counts, at once and afterwards.
	back = m.Lend("s", core.PermBypass)
	_ = m.Set("s", core.PermPlan)
	is("the person chose", core.PermPlan, core.PermPlan)
	_ = m.SetInRun("s", core.PermAcceptEdits)
	back()
	is("after it", core.PermAcceptEdits, core.PermAcceptEdits)
}
