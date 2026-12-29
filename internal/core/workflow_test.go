package core

import (
	"errors"
	"testing"
)

func TestWorkflowRunTransitions(t *testing.T) {
	all := []WorkflowRunState{WorkflowRunning, WorkflowPaused, WorkflowCompleted, WorkflowFailed, WorkflowCancelled}
	legal := map[[2]WorkflowRunState]bool{
		{WorkflowRunning, WorkflowPaused}: true, {WorkflowRunning, WorkflowCompleted}: true,
		{WorkflowRunning, WorkflowFailed}: true, {WorkflowRunning, WorkflowCancelled}: true,
		{WorkflowPaused, WorkflowRunning}: true, {WorkflowPaused, WorkflowCancelled}: true,
		{WorkflowFailed, WorkflowRunning}: true, {WorkflowFailed, WorkflowCancelled}: true,
	}
	for _, from := range all {
		for _, to := range all {
			got, err := from.TransitionTo(to)
			if legal[[2]WorkflowRunState{from, to}] {
				if err != nil || got != to {
					t.Errorf("%s -> %s refused: %v", from, to, err)
				}
			} else if !errors.Is(err, ErrInvalidTransition) || got != from {
				t.Errorf("%s -> %s allowed", from, to)
			}
		}
	}
	if _, err := WorkflowRunning.TransitionTo("bogus"); err == nil {
		t.Error("unknown state allowed")
	}
}

func TestNarrowPermissionMode(t *testing.T) {
	cases := []struct{ m, c, want PermissionMode }{
		{PermBypass, PermPlan, PermPlan},
		{PermManual, PermPlan, PermPlan},
		{PermPlan, PermAuto, PermPlan},
		{PermAuto, "", PermAuto},
		{PermAcceptEdits, PermManual, PermManual},
		{PermDontAsk, PermAuto, PermDontAsk},
		{PermAuto, PermDontAsk, PermDontAsk},
		{PermManual, PermDontAsk, PermDontAsk},
		{PermDontAsk, PermPlan, PermPlan},
		{PermManual, PermBypass, PermManual},
		{"", PermPlan, PermPlan},
	}
	for _, c := range cases {
		if got := NarrowPermissionMode(c.m, c.c); got != c.want {
			t.Errorf("narrow(%s, %s) = %s, want %s", c.m, c.c, got, c.want)
		}
	}
}
