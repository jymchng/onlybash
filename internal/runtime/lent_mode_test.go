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
	m.allow("s", "before")
	rule := func(r string) func([]string) []string {
		return func(old []string) []string { return append(old, r) }
	}
	m.hookRules("s").change("allow", rule("before"))
	back := m.Lend("s", core.PermBypass, true)
	is("lent", core.PermBypass, core.PermManual)
	m.allow("s", "by the run")
	m.hookRules("s").change("allow", rule("by the run"))
	m.hookRules("s").change("deny", rule("by the run"))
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
	if !m.allowed("s", "before") || m.allowed("s", "by the run") || len(m.hookRules("s").list("allow")) != 1 || len(m.hookRules("s").list("deny")) != 1 {
		t.Errorf("rules: %v, by hooks %v", m.rules, m.hookRules("s").lists)
	}
	if was := m.wasBeforePlan("s"); was != "" {
		t.Errorf("the run's plan is left: %s", was)
	}
	if stored != "manual " {
		t.Errorf("stored: %s", stored)
	}

	// What the person chooses meanwhile counts, at once and afterwards.
	back = m.Lend("s", core.PermBypass, false)
	_ = m.Set("s", core.PermPlan)
	is("the person chose", core.PermPlan, core.PermPlan)
	_ = m.SetInRun("s", core.PermAcceptEdits)
	back()
	is("after it", core.PermAcceptEdits, core.PermAcceptEdits)
}
