package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/teamtask"
)

// The tools of two agents work on one list, and take todo_write's place.
func TestTeamTools(t *testing.T) {
	t.Parallel()
	list := teamtask.New(t.TempDir()).Of("ses_1")
	told := 0
	agent := func(me string) func(name, args string) toolResult {
		r := newToolRegistry()
		r.register((&EngineImpl{}).todoTool(&Config{}, nil))
		(&EngineImpl{}).registerTeam(r, &Config{Team: &Team{Tasks: list, Me: me, Changed: func() { told++ }}}, nil)
		if r.has("todo_write") {
			t.Error("todo_write is there too")
		}
		return func(name, args string) toolResult {
			return r.dispatch(context.Background(), model.ToolCall{Name: name, Arguments: args}, false)
		}
	}
	lead, ann, bob := agent(teamtask.Lead), agent("ann"), agent("bob")
	for _, c := range []struct {
		do         func(name, args string) toolResult
		name, args string
		want       string // in the result; "!" means an error
	}{
		{lead, "task_create", `{"subject":"Design","description":"All of it"}`, `"id":"1"`},
		{lead, "task_create", `{"subject":"Build","blocked_by":["1"]}`, `"blocked_by":["1"]`},
		{ann, "task_update", `{"task_id":"1","status":"in_progress"}`, `"owner":"ann"`},
		{bob, "task_update", `{"task_id":"1","status":"in_progress"}`, `!belongs to ann`},
		{bob, "task_update", `{"task_id":"2","status":"in_progress"}`, `!waits for 1`},
		{ann, "task_update", `{"task_id":"1","status":"completed"}`, `"completed"`},
		{bob, "task_get", `{"task_id":"1"}`, `All of it`},
		{bob, "task_update", `{"task_id":"2","status":"in_progress"}`, `"owner":"bob"`},
		{bob, "task_get", `{"task_id":"7"}`, `!no task`},
		{bob, "task_update", `{"task_id":"2","status":"done"}`, `!status must be`},
	} {
		res := c.do(c.name, c.args)
		want, bad := strings.CutPrefix(c.want, "!")
		if got := res.encode(); res.IsError != bad || !strings.Contains(strings.ReplaceAll(got, `\"`, `"`), want) {
			t.Errorf("%s %s: %s", c.name, c.args, got)
		}
	}
	all := ann("task_list", "")
	if got := all.encode(); strings.Contains(got, "All of it") || strings.Contains(got, "blocked_by") {
		t.Errorf("the list has descriptions, or waits for what is done: %s", got)
	}
	if told != 5 {
		t.Errorf("the screens were told %d times", told)
	}
	if s := teamSummary(all.Data); s != "2 tasks" {
		t.Error(s)
	}
	if claudeToolName("task_update") != "TaskUpdate" {
		t.Error(claudeToolName("task_update"))
	}
}
