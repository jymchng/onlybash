package server

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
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
	mark := func(task *core.Task, key string) *core.Task {
		t.Helper()
		task.Metadata = map[string]string{key: "true"}
		if err := srv.Store.UpdateTask(context.Background(), task, task.Version); err != nil {
			t.Fatal(err)
		}
		return task
	}
	planner := add("tsk_plan", "", "ses_plan", core.PermPlan)
	worker := add("tsk_work", "", "ses_work", core.PermAuto)
	add("tsk_mid", "tsk_plan", "ses_mid", core.PermPlan)
	mark(add("tsk_reads", "tsk_plan", "ses_reads", core.PermPlan), onlyReadsKey)
	mark(add("tsk_alone", "", "ses_alone", core.PermPlan), runtime.UnattendedKey)
	add("tsk_later", "", "ses_later", core.PermAuto)
	add("tsk_left", "", "ses_left", core.PermPlan)
	for session, mode := range map[string]core.PermissionMode{"ses_later": core.PermPlan, "ses_left": core.PermAuto} {
		if err := srv.modes.Set(session, mode); err != nil {
			t.Fatal(err)
		}
	}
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
		{add("tsk_6", "tsk_reads", "ses_6", core.PermPlan), "ses_plan", false},
		{add("tsk_7", "tsk_alone", "ses_7", core.PermPlan), "ses_alone", false}, // --bg
		{add("tsk_8", "tsk_later", "ses_8", core.PermPlan), "ses_later", true},  // Shift+Tab
		{add("tsk_9", "tsk_left", "ses_9", core.PermPlan), "ses_left", false},   // the plan was accepted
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
