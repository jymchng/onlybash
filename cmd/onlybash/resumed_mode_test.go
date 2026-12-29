package main

import (
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestResumedMode(t *testing.T) {
	const (
		plan, manual, edits, auto, bypass = core.PermPlan, core.PermManual, core.PermAcceptEdits, core.PermAuto, core.PermBypass
	)
	for _, c := range []struct {
		name                  string
		was, launch           core.PermissionMode
		live, fresh, noBypass bool
		want                  core.PermissionMode
	}{
		{"by id", edits, bypass, false, false, false, edits},
		{"by id, manual under a wider default", manual, bypass, false, false, false, manual},
		{"bypass is not taken up again", bypass, auto, false, false, false, auto},
		{"bypass by default", bypass, bypass, false, false, false, bypass},
		{"attached", bypass, auto, true, false, false, bypass},
		{"attached, bypass disabled", bypass, auto, true, false, true, manual},
		{"bypass disabled", bypass, auto, false, false, true, auto},
		{"picked or -p: as a new one", auto, manual, false, true, false, manual},
		{"picked or -p: plan stays", plan, auto, false, true, false, plan},
		{"picked or -p: never wider", edits, bypass, false, true, false, edits},
		{"picked or -p: dontAsk refuses what auto runs", core.PermDontAsk, auto, false, true, false, core.PermDontAsk},
		{"nothing stored", "", auto, false, false, false, auto},
	} {
		if got := resumedMode(c.was, c.launch, c.live, c.fresh, c.noBypass); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
