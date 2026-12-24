package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/teamtask"
)

// A subagent works on the list of the conversation it belongs to; when it is
// gone without finishing, its task is free again. Off, there is no list.
func TestTeamTasksOfASubagent(t *testing.T) {
	claim := []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "task_update", Arguments: `{"task_id":"1","status":"in_progress"}`}}},
		{Err: context.DeadlineExceeded},
	}
	srv, _, sp, _ := spawnHarness(t, claim)
	lead := sp.session.ID
	if tasks, err := srv.TeamTasks(lead); err != nil || tasks != nil || srv.executor.teamFor(lead, sp.session, &core.Agent{}) != nil {
		t.Fatalf("teams are on: %v %v", tasks, err)
	}
	t.Setenv("ONLYBASH_EXPERIMENTAL_AGENT_TEAMS", "1")
	list := srv.teamTasks.Of(lead)
	if _, err := list.Create("Test the parser", "", nil); err != nil {
		t.Fatal(err)
	}
	var seen []*teamtask.Task
	change := srv.executor.onChange
	srv.executor.onChange = func(n api.Notification) {
		if n.Type == "team.tasks" && n.SessionID == lead {
			tasks, _ := srv.TeamTasks(lead)
			seen = append(seen, tasks...)
		}
		if change != nil {
			change(n)
		}
	}
	d := &delegator{exec: srv.executor, parent: sp.task}
	if _, err := d.Delegate(context.Background(), "explorer", "work"); err == nil {
		t.Fatal("the subagent did not fail")
	}
	got, _ := json.Marshal(seen)
	if len(seen) != 2 || !strings.HasPrefix(seen[0].Owner, "explorer-") || seen[0].Status != teamtask.InProgress ||
		seen[1].Owner != "" || seen[1].Status != teamtask.Pending {
		t.Errorf("%s", got)
	}
}
