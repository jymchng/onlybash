package main

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// The doctor says that commands run open where they do, and only there.
func TestSandboxTestSaysWhatHolds(t *testing.T) {
	none := errs.Errorf("not allowed here (%w)", sandbox.ErrMissing)
	busy := errs.Errorf("the probe did not finish (%w)", sandbox.ErrUnavailable)
	yes, no := true, false
	for _, c := range []struct {
		fail *bool
		err  error
		open bool
	}{{&no, none, true}, {&no, busy, false}, {&yes, none, false}, {nil, none, false}} {
		st := &config.Settings{Sandbox: &config.SandboxSettings{Mode: "workspace-write", FailIfUnavailable: c.fail}}
		result, issue := sandboxTest(st, c.err)
		if open := strings.Contains(result, "WITHOUT"); open != c.open || open == strings.Contains(result, "no command can run") || issue == "" {
			t.Errorf("%v: %q, %q", c.err, result, issue)
		}
	}
	if result, issue := sandboxTest(&config.Settings{}, nil); result != "commands are confined" || issue != "" {
		t.Error(result, issue)
	}
}
