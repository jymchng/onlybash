package server

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// A subagent learns from the task at the top that its conversation was started
// in plan mode. The mode of an agent on the way does not count.
func TestConversationPlans(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	seedAgentAndTask(t, srv, "x")
	add := func(id, parent, session string, mode core.PermissionMode) *core.Task {
		t.Helper()
		task := &core.Task{ID: id, AgentID: "agt_test", ParentTaskID: parent, SessionID: session, State: core.TaskAccepted, Input: "x", CreatedAt: core.Now(), Version: 1,
			Execution: core.ExecutionConfig{PermissionMode: mode}}
		if err := srv.Store.CreateTask(context.Background(), task); err != nil {
			t.Fatal(err)
		}
		return task
	}
	planner := add("tsk_plan", "", "ses_plan", core.PermPlan)
	worker := add("tsk_work", "", "ses_work", core.PermAuto)
	add("tsk_mid", "tsk_plan", "ses_mid", core.PermPlan)
	for _, c := range []struct {
		task  *core.Task
		of    string
		plans bool
	}{
		{add("tsk_1", "tsk_plan", "ses_1", core.PermPlan), "ses_plan", true},
		{add("tsk_2", "tsk_mid", "ses_2", core.PermPlan), "ses_plan", true},
		{add("tsk_3", "tsk_work", "ses_3", core.PermPlan), "ses_work", false}, // only this agent reads
		{add("tsk_4", "tsk_plan", "ses_4", core.PermPlan), "ses_other", false},
		{add("tsk_5", "tsk_gone", "ses_5", core.PermPlan), "ses_plan", false},
	} {
		if got := exec.conversationPlans(context.Background(), c.task, c.of)(); got != c.plans {
			t.Errorf("%s: %v", c.task.ID, got)
		}
	}
	for _, task := range []*core.Task{planner, worker} {
		if exec.conversationPlans(context.Background(), task, task.SessionID) != nil {
			t.Errorf("%s is no subagent", task.ID)
		}
	}
}
