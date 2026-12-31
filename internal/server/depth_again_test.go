package server

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// A subagent that is written to again starts others from where it stands, not
// as if it were the main conversation: one in the third layer starts none, one
// above it still does.
func TestDepthOfAnAgentWrittenToAgain(t *testing.T) {
	for name, c := range map[string]struct {
		layer, starts int
	}{"the third layer": {3, 0}, "the second": {2, 1}} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			srv, _ := socketHarness(t, []model.FakeTurn{
				{ToolCalls: []model.ToolCall{{ID: "c1", Name: "task", Arguments: `{"agent_id":"agt_test","input":"deeper"}`}}}, {Text: "ok"}, {Text: "ok"}, {Text: "ok"}})
			ag, _ := seedAgentAndTask(t, srv, "x")
			var up, last *core.Task
			for i := range c.layer + 1 { // the main conversation, and one below the other
				id := string(rune('0' + i))
				s := &core.Session{ID: "ses_" + id, AgentID: ag.ID, Title: id, MachineID: "machine-test", Status: "active", CreatedAt: core.Now(), UpdatedAt: core.Now(), Version: 1}
				k := &core.Task{ID: "tsk_" + id, AgentID: ag.ID, SessionID: s.ID, State: core.TaskCompleted, Input: "in", Execution: ag.Execution, CreatedAt: core.Now(), Version: 1,
					Metadata: map[string]string{"description": "layer " + id}}
				if last != nil {
					k.ParentTaskID, k.Metadata["delegated"] = last.ID, "true"
				}
				if err := srv.Store.CreateSession(ctx, s); err != nil {
					t.Fatal(err)
				}
				if err := srv.Store.CreateTask(ctx, k); err != nil {
					t.Fatal(err)
				}
				if err := srv.modes.Set(s.ID, core.PermBypass); err != nil {
					t.Fatal(err)
				}
				up, last = last, k
			}
			s, err := srv.Store.GetSession(ctx, up.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			d, err := (&messenger{exec: srv.executor, task: up, session: s}).Send(ctx, last.SessionID, "go on")
			if err != nil {
				t.Fatal(err)
			}
			waitTask(t, srv, d.TaskID)
			if below, err := srv.Store.ListTasks(ctx, store.TaskFilter{ParentTaskID: d.TaskID}); err != nil || len(below) != c.starts {
				t.Errorf("it started %d agents, want %d (%v)", len(below), c.starts, err)
			}
		})
	}
}
