package main

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// The usage of a goal-max run left out its subagents, and a phase whose model
// has no price counted as free.
func TestGoalFlowCost(t *testing.T) {
	c, _, session := goalFlowServer(t, model.NewFake(nil))
	ctx := context.Background()
	phase := func(id string, spent core.TaskSpending) {
		t.Helper()
		if err := flowStore.CreateTask(ctx, &core.Task{ID: id, AgentID: "agt_g", SessionID: session, State: core.TaskCompleted, CreatedAt: core.Now(), Version: 1, Spent: &spent}); err != nil {
			t.Fatal(err)
		}
		if err := flowStore.AppendEvent(ctx, &core.Event{ID: "evt_" + id, TaskID: id, SessionID: session, Type: "task.completed", At: core.Now(),
			Data: map[string]any{"input_tokens": 10, "output_tokens": 5, "cache_read_tokens": 100, "cache_write_tokens": 7, "cost_usd": 0.5}}); err != nil {
			t.Fatal(err)
		}
	}
	half := 0.5
	phase("tsk_a", core.TaskSpending{SpendingGroup: core.SpendingGroup{CostUSD: &half}, OthersUSD: 2})
	phase("tsk_b", core.TaskSpending{SpendingGroup: core.SpendingGroup{CostUSD: &half}})
	run := &core.WorkflowRun{ID: "run_1", SessionID: session, PhaseTasks: []string{"tsk_a", "tsk_b"}}
	u := goalFlowSummary(ctx, c, run).Usage
	if u["cost_usd"] != 3.0 || u["input_tokens"] != int64(20) || u["cache_read_input_tokens"] != int64(200) || u["cache_creation_input_tokens"] != int64(14) {
		t.Errorf("%v", u)
	}
	phase("tsk_c", core.TaskSpending{SpendingGroup: core.SpendingGroup{UnpricedTokens: 15}})
	run.PhaseTasks = append(run.PhaseTasks, "tsk_c")
	if u := goalFlowSummary(ctx, c, run).Usage; u["cost_usd"] != nil {
		t.Errorf("without a price: %v", u)
	}
}
