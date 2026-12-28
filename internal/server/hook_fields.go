package server

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/runtime"
)

// hookFields are for the hooks of a run of the main conversation, or of one of
// its subagents.
func (e *Executor) hookFields(task *core.Task, session *core.Session, conversation string) *runtime.HookFields {
	f := &runtime.HookFields{Conversation: conversation, Waiting: func(ctx context.Context) map[string]any {
		out := map[string]any{"background_tasks": e.backgroundTasks(ctx, conversation, task.ID)}
		if crons, ok := e.srv.schedules.sessionCrons(ctx, conversation); ok {
			out["session_crons"] = crons
		}
		return out
	}}
	if conversation != session.ID {
		f.MainTranscript = filepath.Join(e.srv.sessionFolder(conversation), "memory", "transcript.json")
	}
	return f
}

// maxHookText is how much of a command, description or prompt a hook gets.
const maxHookText = 1000

func hookClip(s string) string {
	if r := []rune(s); len(r) > maxHookText {
		return fmt.Sprintf("%s… [+%d chars]", string(r[:maxHookText]), len(r)-maxHookText)
	}
	return s
}

// backgroundTasks is what still runs for a conversation, with Claude Code's
// field names. self is the task whose hook asks.
func (e *Executor) backgroundTasks(ctx context.Context, conversation, self string) []map[string]any {
	out := []map[string]any{}
	for _, sh := range e.srv.shells.List(conversation) {
		if !sh.Background || sh.State != runtime.ShellRunning {
			continue
		}
		t := map[string]any{"id": sh.ID, "type": "shell", "status": "running", "description": hookClip(cmp.Or(sh.Description, sh.Command))}
		switch {
		case sh.Workflow != nil:
			t["type"], t["name"] = "workflow", sh.Workflow.Name
		case sh.MCP:
			t["type"] = "MCP task"
		case sh.Monitor != "":
			t["type"], t["command"] = "monitor", hookClip(sh.Command)
		default:
			t["command"] = hookClip(sh.Command)
		}
		out = append(out, t)
	}
	tree, err := api.SessionTaskTree(ctx, e.srv.Store, conversation)
	if err != nil {
		return out
	}
	mine := map[string]bool{}
	for _, t := range tree {
		mine[t.ID] = t.SessionID == conversation
	}
	for _, t := range tree {
		if t.ID == self || !mine[t.ParentTaskID] || t.Metadata[scriptKey] != "" || !e.active(t.ID) {
			continue
		}
		name := t.Metadata["agent_definition"]
		if ag, err := e.srv.Store.GetAgent(ctx, t.AgentID); name == "" && err == nil {
			name = ag.Name
		}
		row := map[string]any{"id": t.ID, "type": "subagent", "status": "running", "description": hookClip(cmp.Or(t.Metadata["description"], t.Input)), "agent_type": name}
		if mate := t.Metadata[teammateKey]; mate != "" {
			delete(row, "agent_type")
			row["type"], row["description"] = "teammate", mate
		}
		out = append(out, row)
	}
	return out
}

// sessionCrons are the reminders of a conversation, those of /loop included. A
// time that a cron expression cannot say has no schedule.
func (h *scheduler) sessionCrons(ctx context.Context, conversation string) (out []map[string]any, ok bool) {
	if h == nil {
		return nil, false
	}
	list, err := h.mine(ctx)
	if err != nil {
		return nil, false
	}
	out = []map[string]any{}
	for _, s := range list {
		if s.Reminder == "" || s.SessionID != conversation || s.Status != core.ScheduleActive {
			continue
		}
		c := map[string]any{"id": s.ID, "recurring": s.Repeats(), "prompt": hookClip(s.Prompt)}
		if cron := s.Cron(); cron != "" {
			c["schedule"] = cron
		}
		out = append(out, c)
	}
	return out, true
}

// sourceOf is where the definition of an MCP server came from, as hooks hear
// it. own are those of the run's agent.
func sourceOf(entries, own []mcp.Entry, server string) string {
	named := func(e mcp.Entry) bool { return e.Name == server }
	i := slices.IndexFunc(entries, named)
	switch {
	case i < 0:
		return ""
	case entries[i].Managed:
		return "managed"
	case slices.ContainsFunc(own, named):
		return "agent"
	}
	return string(entries[i].Scope)
}
