package server

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// What /btw and /recap cost was in no conversation: a copy answers them, and
// is deleted then. The budget of the conversation did not see it either.
func TestAsideIsPaidByItsConversation(t *testing.T) {
	srv := budgetServer(t, nil, `,"defaultSessionBudgetUsd":3.5`, nil) // each reply costs $1
	ctx := context.Background()
	first := budgetTurn(t, srv, 1, 0, core.ExecutionConfig{})
	ask := func(id string, md map[string]string) {
		t.Helper()
		task := &core.Task{ID: id, AgentID: "agt_test", State: core.TaskAccepted, Input: "why?", CreatedAt: core.Now(), Version: 1, Metadata: md}
		if err := srv.Store.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		if err := srv.executor.Run(ctx, id); err != nil {
			t.Fatal(err)
		}
		if got := waitTask(t, srv, id); got.State != core.TaskCompleted {
			t.Fatalf("%s: %s %q", id, got.State, got.Error)
		}
	}
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	c := client.New(hs.URL)
	paid := func(want float64) {
		t.Helper()
		sum, err := c.ConversationSpending(ctx, first.SessionID)
		if err != nil || sum.CostUSD == nil || *sum.CostUSD != want {
			t.Fatalf("%+v %v, want $%v", sum, err, want)
		}
	}
	paid(1)
	ask("tsk_aside", map[string]string{"no_session_persistence": "true", core.MetaAsideOf: first.SessionID})
	paid(2)
	// One that names no conversation, or is none that leaves nothing, is its own.
	ask("tsk_other", map[string]string{"no_session_persistence": "true", core.MetaAsideOf: "ses_none"})
	ask("tsk_kept", map[string]string{core.MetaAsideOf: first.SessionID})
	paid(2)
	if got := budgetTurn(t, srv, 2, 0, core.ExecutionConfig{}); got.State != core.TaskCompleted || got.Spent.OthersUSD != 1 {
		t.Errorf("the turn after it: %s %+v", got.State, got.Spent)
	}
	paid(3)
	if got := budgetTurn(t, srv, 3, 0, core.ExecutionConfig{}); got.State != core.TaskFailed {
		t.Errorf("$4 of $3.50: %s", got.State)
	}
}
