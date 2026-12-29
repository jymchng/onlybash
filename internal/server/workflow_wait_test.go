package server

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/workflow"
	"github.com/jymchng/onlybash/internal/workflow/goalflow"
)

// A goal-max run does not use up its attempts while the provider is away: it
// says so, waits, and goes on.
func TestGoalFlowProviderAway(t *testing.T) {
	down := model.ScriptStep{Phase: "implement_goal", Err: fmt.Errorf("the service is down: %w", model.ErrUnavailable)}
	f := newFlowServer(t, model.NewScript(down, implemented("one"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{}}))), true)
	run, err := f.s.Workflows().Start(context.Background(), f.sess.ID, goalflow.Name, "one goal", workflow.StartOptions{Goals: []string{"only"}})
	if err != nil {
		t.Fatal(err)
	}
	r := f.wait(t, run.ID, core.WorkflowPaused)
	if r.PauseReason != "provider_away" || !strings.Contains(r.PauseDetail, "the service is down") || r.ResumeAt == nil || time.Until(*r.ResumeAt) > time.Minute {
		t.Fatalf("%+v", r)
	}
	if f.s.IdleFor() > 0 {
		t.Fatal("the daemon would leave while a run waits")
	}
	if _, err := f.s.Workflows().Resume(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	done := f.wait(t, run.ID, core.WorkflowCompleted)
	if c := f.context(t, done); c.Goals.Goals[0].Attempts != 1 || done.PauseDetail != "" {
		t.Fatalf("attempts %d, %+v", c.Goals.Goals[0].Attempts, done)
	}
}
