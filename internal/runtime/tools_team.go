package runtime

// task_create, task_get, task_list and task_update, Claude Code's Task tools:
// the list a conversation and its agents share while agent teams are on
// (card #416). They take the place of todo_write, as there.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/teamtask"
)

// Team is a run's place in its conversation's team.
type Team struct {
	Tasks *teamtask.List
	Me    string // teamtask.Lead, or the agent's name
	// Changed tells the screens that the list is another one.
	Changed func()
}

type teamTaskArgs struct {
	ID          string   `json:"task_id"`
	Subject     string   `json:"subject"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Owner       *string  `json:"owner"`
	BlockedBy   []string `json:"blocked_by"`
	Unblock     []string `json:"unblock"`
}

const taskCreateDescription = `Add a task to the list you share with your agents. Each has a subject in the imperative and what somebody who does not see your conversation needs to do it.
- Make one task per piece of work that one agent can finish alone. Use blocked_by for what must be done before.
- A new task is pending and has no owner.`

const taskUpdateDescription = `Change a task of the shared list.
- status in_progress claims a task that nobody has. Do this before you work on it: if another agent was first you are told who, and take another one.
- Set completed only when it is wholly done; tasks that waited for it can then start. After that call task_list for the next pending task without an owner.
- owner gives the task to an agent by name; "" gives it back.
- status deleted removes it.`

// TaskSummary says how a task stands: "2. Test the parser · in progress (ann)".
func TaskSummary(id, subject, status, owner string) string {
	s := id + ". " + subject + " · " + strings.ReplaceAll(status, "_", " ")
	if owner != "" {
		s += " (" + owner + ")"
	}
	return s
}

// teamSummary is the row of a call in the conversation.
func teamSummary(data map[string]any) string {
	switch v := data["task"].(type) {
	case *teamtask.Task:
		return TaskSummary(v.ID, v.Subject, v.Status, v.Owner)
	case []*teamtask.Task:
		return fmt.Sprintf("%d %s", len(v), pluralWord(len(v), "task", "tasks"))
	}
	return ""
}

// teamTools are the tools of a team. Their parameters are read when a run
// offers them, which is a fraction of the code that builds them.
var teamTools = [...]struct{ name, text, parameters string }{
	{"task_create", taskCreateDescription, `{"type":"object","required":["subject"],"properties":{
"subject":{"type":"string","description":"The task in a few words, e.g. \"Test the parser\"."},
"description":{"type":"string","description":"What is to be done, and when it is done."},
"blocked_by":{"type":"array","items":{"type":"string"},"description":"Tasks that must be completed first."}}}`},
	{"task_update", taskUpdateDescription, `{"type":"object","required":["task_id"],"properties":{
"task_id":{"type":"string","description":"The task's number, as task_list shows it."},
"status":{"type":"string","enum":["pending","in_progress","completed","deleted"]},
"owner":{"type":"string","description":"The agent that has it."},
"subject":{"type":"string","description":"A new subject."},
"description":{"type":"string","description":"A new description."},
"blocked_by":{"type":"array","items":{"type":"string"},"description":"More tasks that must be completed first."},
"unblock":{"type":"array","items":{"type":"string"},"description":"Tasks it no longer waits for."}}}`},
	{"task_get", "Read one task of the shared list with its description.", `{"type":"object","required":["task_id"],"properties":{
"task_id":{"type":"string","description":"The task's number, as task_list shows it."}}}`},
	{"task_list", "List the shared tasks: number, subject, status, owner, and the unfinished tasks each waits for.",
		`{"type":"object","required":[],"properties":{}}`},
}

// registerTeam offers the tools of a team, and not todo_write beside them.
func registerTeam(r *toolRegistry, t *Team) {
	r.remove("todo_write")
	for _, d := range teamTools {
		var parameters map[string]any
		_ = json.Unmarshal([]byte(d.parameters), &parameters) // TestToolSchemasAreComplete reads them
		r.register(tool{
			schema: model.ToolSchema{Name: d.name, Description: d.text, Parameters: parameters},
			exec: func(_ context.Context, raw json.RawMessage) toolResult {
				var args teamTaskArgs
				err := decodeArgs(raw, &args)
				var out any
				if err == nil {
					out, err = t.call(d.name, &args)
				}
				if err != nil {
					return errorResult("%v", err)
				}
				return toolResult{Data: map[string]any{"task": out}}
			},
		})
	}
}

func (t *Team) call(name string, a *teamTaskArgs) (out any, err error) {
	switch name {
	case "task_get":
		return t.Tasks.Get(a.ID)
	case "task_list":
		tasks, err := t.Tasks.All()
		return teamtask.Waiting(tasks), err
	case "task_create":
		out, err = t.Tasks.Create(a.Subject, a.Description, a.BlockedBy)
	default:
		out, err = t.Tasks.Update(a.ID, t.Me, teamtask.Change{Subject: a.Subject, Description: a.Description,
			Status: a.Status, Owner: a.Owner, Block: a.BlockedBy, Unblock: a.Unblock})
	}
	if err == nil && t.Changed != nil {
		t.Changed()
	}
	return out, err
}
