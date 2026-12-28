package tui

import (
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #487: plan mode turned on in dontAsk mode still asks nobody, also
// before the first prompt, when the daemon knows of no mode yet.
func TestPlanAfterDontAskIsSaid(t *testing.T) {
	m := newModel(plainOpts())
	m.opts.Permission = core.PermDontAsk
	m.choosePermission(core.PermPlan)
	m.choosePermission(core.PermPlan)
	if md := taskMetadata(&m.opts); md["dont_ask_plan"] != "true" {
		t.Errorf("not said: %v", md)
	}
	m.choosePermission(core.PermManual)
	m.choosePermission(core.PermPlan)
	if md := taskMetadata(&m.opts); md["dont_ask_plan"] != "" {
		t.Errorf("said after manual mode: %v", md)
	}
}
