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

// teamSummary is the row of a call in the conversation.
func teamSummary(data map[string]any) string {
	switch v := data["task"].(type) {
	case teamtask.Task:
		s := v.ID + ". " + v.Subject + " · " + strings.ReplaceAll(v.Status, "_", " ")
		if v.Owner != "" {
			s += " (" + v.Owner + ")"
		}
		return s
	case []teamtask.Task:
		return fmt.Sprintf("%d %s", len(v), pluralWord(len(v), "task", "tasks"))
	}
	return ""
}

// registerTeam offers the tools of a team, and not todo_write beside them.
func registerTeam(r *toolRegistry, t *Team) {
	r.remove("todo_write")
	id := stringSchema("The task's number, as task_list shows it.")
	ids := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
	}
	subject, description := stringSchema("The task in a few words, e.g. \"Test the parser\"."), stringSchema("What is to be done, and when it is done.")
	add := func(name, text string, required []string, props map[string]any, do func(teamTaskArgs) (any, error)) {
		if required == nil {
			required = []string{}
		}
		r.register(tool{
			schema: model.ToolSchema{Name: name, Description: text, Parameters: map[string]any{
				"type": "object", "properties": props, "required": required,
			}},
			exec: func(_ context.Context, raw json.RawMessage) toolResult {
				var args teamTaskArgs
				if err := decodeArgs(raw, &args); err != nil {
					return errorResult("%v", err)
				}
				out, err := do(args)
				if err != nil {
					return errorResult("%v", err)
				}
				return toolResult{Data: map[string]any{"task": out}}
			},
		})
	}
	changed := func(task teamtask.Task, err error) (any, error) {
		if err == nil && t.Changed != nil {
			t.Changed()
		}
		return task, err
	}
	add("task_create", taskCreateDescription, []string{"subject"}, map[string]any{
		"subject": subject, "description": description, "blocked_by": ids("Tasks that must be completed first."),
	}, func(a teamTaskArgs) (any, error) {
		return changed(t.Tasks.Create(a.Subject, a.Description, a.BlockedBy))
	})
	add("task_update", taskUpdateDescription, []string{"task_id"}, map[string]any{
		"task_id": id, "subject": subject, "description": description,
		"status":     map[string]any{"type": "string", "enum": []string{teamtask.Pending, teamtask.InProgress, teamtask.Completed, teamtask.Deleted}},
		"owner":      stringSchema("The agent that has it."),
		"blocked_by": ids("More tasks that must be completed first."), "unblock": ids("Tasks it no longer waits for."),
	}, func(a teamTaskArgs) (any, error) {
		return changed(t.Tasks.Update(a.ID, t.Me, teamtask.Change{Subject: a.Subject, Description: a.Description,
			Status: a.Status, Owner: a.Owner, Block: a.BlockedBy, Unblock: a.Unblock}))
	})
	add("task_get", "Read one task of the shared list with its description.", []string{"task_id"}, map[string]any{"task_id": id},
		func(a teamTaskArgs) (any, error) { return t.Tasks.Get(a.ID) })
	add("task_list", "List the shared tasks: number, subject, status, owner, and the unfinished tasks each waits for.", nil, map[string]any{},
		func(teamTaskArgs) (any, error) {
			tasks, err := t.Tasks.All()
			for i := range tasks {
				tasks[i].Description = ""
			}
			return teamtask.Waiting(tasks), err
		})
}
