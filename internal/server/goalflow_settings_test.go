package server

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// PRD-026: settings goalFlow reach a run started over the API: the
// per-phase model is the one the phase's request carries, skipClarify
// starts at decide_goals, and the attempt budget is the run's.
func TestGoalFlowSettingsApplied(t *testing.T) {
	script := model.NewScript(
		step("decide_goals", tc("finalize_goals", map[string]any{"goals": []string{"only"}})),
		implemented("a"), verified(true),
		step("summarize", tc("complete_workflow", map[string]any{"summary": "done", "files": []string{"a.go"}})),
	)
	f := newFlowServerAt(t, script, true, t.TempDir(), "", func(c *config.Config) {
		c.GoalFlow = config.GoalFlowConfig{SkipClarify: true, MaxPhaseAttempts: 3, Models: map[string]string{"implement_goal": "fake-impl"}}
	})
	c := f.client(t)
	run, err := c.StartWorkflow(context.Background(), f.sess.ID, client.StartWorkflowRequest{Intent: "one thing"})
	if err != nil {
		t.Fatal(err)
	}
	evs := runEvents(t, c, run.ID, "workflow.completed")
	first := ""
	for _, e := range evs {
		if e.Type == "workflow.phase" {
			if first == "" {
				first, _ = e.Data["phase"].(string)
				if e.Data["attempt_limit"] != float64(3) {
					t.Errorf("attempt limit %v", e.Data["attempt_limit"])
				}
			}
		}
	}
	if first != "decide_goals" {
		t.Fatalf("first phase %q", first)
	}
	for i, req := range script.Requests() {
		phase := script.Phases()[i]
		if (phase == "implement_goal") != (req.Model == "fake-impl") {
			t.Fatalf("phase %s ran on model %q", phase, req.Model)
		}
	}
}

// S15: ONLYBASH_DISABLE_GOAL_FLOW refuses new runs and keeps reads.
func TestGoalFlowDisabled(t *testing.T) {
	f := newFlowServerAt(t, model.NewScript(), true, t.TempDir(), "", func(c *config.Config) { c.GoalFlow.Disabled = true })
	c := f.client(t)
	ctx := context.Background()
	_, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "x"})
	if client.ErrorCode(err) != "goal_flow_disabled" {
		t.Fatalf("start: %v", err)
	}
	if runs, err := c.ListWorkflowRuns(ctx, "", ""); err != nil || len(runs) != 0 {
		t.Fatalf("reads: %v %v", runs, err)
	}
	if infos, err := c.ListWorkflows(ctx); err != nil || len(infos) == 0 {
		t.Fatalf("catalog: %v", err)
	}
}

// GET /v1/workflow-runs lists every session's runs, by session and state.
func TestListAllWorkflowRuns(t *testing.T) {
	script := model.NewScript(step("clarify", model.ToolCall{}))
	f := newFlowServer(t, script, true)
	c := f.client(t)
	ctx := context.Background()
	run, err := c.StartWorkflow(ctx, f.sess.ID, client.StartWorkflowRequest{Intent: "list me"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CancelWorkflowRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	f.wait(t, run.ID, core.WorkflowCancelled)
	all, err := c.ListWorkflowRuns(ctx, "", "")
	if err != nil || len(all) != 1 || all[0].ID != run.ID {
		t.Fatalf("all: %v %v", all, err)
	}
	if none, _ := c.ListWorkflowRuns(ctx, "ses_other", ""); len(none) != 0 {
		t.Fatalf("other session: %v", none)
	}
	if none, _ := c.ListWorkflowRuns(ctx, "", "running"); len(none) != 0 {
		t.Fatalf("running: %v", none)
	}
}
