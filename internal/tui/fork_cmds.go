package tui

// /fork and /subtask: work that goes on with a copy of this conversation
// while the person stays in it.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// forkedMsg reports /fork.
type forkedMsg struct {
	command, id, title string
	prompted           bool
	err                error
}

// forkCommand runs /fork [prompt]: a copy of the conversation becomes a
// background session, which starts on the prompt or waits for one.
func (m *model) forkCommand(args string) tea.Cmd {
	prompt := strings.TrimSpace(args)
	command := strings.TrimSpace("/fork " + prompt)
	if m.sessionID == "" || m.opts.Client == nil {
		m.sessionReply(command, "Nothing to fork yet. Send a message first.", true)
		return nil
	}
	c, agentID, from := m.opts.Client, m.opts.AgentID, m.sessionID
	execution, meta, title := m.opts.turnExecution(), taskMetadata(&m.opts), m.opts.SessionTitle
	delete(meta, "skip_critical_rm") // a session in the background asks (PRD-075)
	meta["unattended"], meta["session_start"] = "true", "fork"
	if title == "" {
		title = titleFromPrompt(m.firstPrompt())
	}
	title = firstNonEmptyStr(title, "Conversation") + " (Fork)"
	if prompt != "" {
		title = titleFromPrompt(prompt)
	}
	ws, _ := os.Getwd()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out := forkedMsg{command: command, title: title, prompted: prompt != ""}
		if out.id, out.err = copySession(ctx, c, agentID, ws, from); out.err != nil {
			return out
		}
		if out.err = c.SetPermissionMode(ctx, out.id, string(execution.PermissionMode)); out.err != nil {
			return out
		}
		if out.err = c.SetSessionBackground(ctx, out.id, true, title); out.err != nil {
			return out
		}
		_ = c.MarkCopy(ctx, out.id, from) // for /tasks; an older daemon has no such field
		if prompt == "" {
			return out
		}
		_, out.err = c.SubmitTask(ctx, agentID, client.TaskSubmit{Input: prompt, SessionID: out.id, Execution: &execution, Metadata: meta}, "")
		return out
	}
}

func (m *model) forked(msg *forkedMsg) tea.Cmd {
	switch {
	case msg.err != nil:
		m.sessionReply(msg.command, "Could not fork. "+m.errText(msg.err, msg.command), true)
	case msg.prompted:
		m.sessionReply(msg.command, fmt.Sprintf("Copy running in the background: %s (%s). You stay here; onlybash attach %s opens it.", msg.title, msg.id, msg.id), false)
	default:
		m.sessionReply(msg.command, fmt.Sprintf("Copy waiting in the background: %s (%s). You stay here; onlybash attach %s opens it for its first prompt.", msg.title, msg.id, msg.id), false)
	}
	return m.loadHub(true)
}

// subtaskMsg reports /subtask.
type subtaskMsg struct {
	command, title, conv string
	sub                  *client.Subtask
	err                  error
}

// subtaskCommand runs /subtask TASK: a subagent with a copy of this
// conversation works on it, and its answer comes back here.
func (m *model) subtaskCommand(args string) tea.Cmd {
	task := strings.TrimSpace(args)
	switch {
	case task == "":
		m.sessionReply("/subtask", "Usage: /subtask <task>. A subagent that has this conversation works on it while you go on.", true)
		return nil
	case m.sessionID == "" || m.opts.Client == nil:
		m.sessionReply("/subtask "+task, "There is no conversation to give along yet. Send a message first.", true)
		return nil
	}
	c, id := m.opts.Client, m.sessionID
	out := subtaskMsg{command: "/subtask " + task, title: titleFromPrompt(task), conv: id}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out.sub, out.err = c.Subtask(ctx, id, task, out.title)
		return out
	}
}

func (m *model) subtaskStarted(msg *subtaskMsg) tea.Cmd {
	if msg.err != nil {
		m.sessionReply(msg.command, "Could not start it. "+m.errText(msg.err, msg.command), true)
		return nil
	}
	m.sessionReply(msg.command, "A subagent with this conversation works on it. Its answer comes back here.", false)
	if msg.conv != m.sessionID {
		return nil // another conversation is on screen by now
	}
	if !containsString(m.rootTasks, msg.sub.ParentTaskID) {
		m.rootTasks = append(m.rootTasks, msg.sub.ParentTaskID)
	}
	now := time.Now()
	m.applySubagentEvent(&core.Event{Type: "subagent.started", TaskID: msg.sub.ParentTaskID, At: now, Data: map[string]any{
		"child_task_id": msg.sub.TaskID, "agent_id": msg.sub.AgentID, "agent_name": "fork", "description": msg.title, "background": true,
	}})
	return tea.Batch(m.loadSubagents(), m.ensurePolling())
}
