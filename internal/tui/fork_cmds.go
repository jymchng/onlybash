package tui

// /fork and /subtask: work that goes on with a copy of this conversation
// while the person stays in it.

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/worktree"
)

// forkedMsg reports /fork.
type forkedMsg struct {
	command, id, title string
	prompted           bool
	where              string // the copy does not simply go into a worktree of its own here
	err                error
}

// forkLimit is how long /fork may take; tests shorten it.
var forkLimit = 15 * time.Second

var errGitSlow = errors.New("git did not answer")

// forkCommand runs /fork [prompt]: a copy of the conversation becomes a
// background session, which starts on the prompt or waits for one.
func (m *model) forkCommand(args string) tea.Cmd {
	prompt := strings.TrimSpace(args)
	command := strings.TrimSpace("/fork " + prompt)
	if m.sessionID == "" || m.opts.Client == nil {
		m.sessionReply(command, i18n.T("Nothing to fork yet. Send a message first."), true)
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
	moved := m.opts.InWorktree != nil
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), forkLimit)
		defer cancel()
		out := forkedMsg{command: command, title: title, prompted: prompt != ""}
		ws, out.where = forkFolder(ctx, ws, moved, meta)
		if ctx.Err() != nil {
			out.err = errGitSlow // not the daemon, which nobody has asked yet
			return out
		}
		if out.id, out.err = c.CopyConversation(ctx, agentID, ws, from); out.err != nil {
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
			if Limits(meta) { // its first prompt keeps them
				out.err = c.Opened(ctx, out.id, meta)
			}
			return out
		}
		_, out.err = c.SubmitTask(ctx, agentID, client.TaskSubmit{Input: prompt, SessionID: out.id, Execution: &execution, Metadata: meta}, "")
		return out
	}
}

// forkFolder is where a copy of a conversation in ws starts, and what the
// person is told about it: the main checkout when ws is in a linked worktree,
// which is the original's.
func forkFolder(ctx context.Context, ws string, moved bool, meta map[string]string) (dir, where string) {
	main, linked := worktree.Main(ctx, ws)
	flag, _ := config.ParseTaskFlag(meta["settings"], false)
	switch {
	case main != "":
		meta[projectDirKey] = main
		return main, i18n.F("It runs in the origin tree, %s.", main)
	case !linked && moved:
		return ws, i18n.F("It runs in the origin tree, %s.", ws)
	case linked || config.Worktrees(ws, flag).BgIsolation == config.IsolateNone:
		return ws, i18n.T("It edits this checkout.")
	}
	return ws, ""
}

func (m *model) forked(msg *forkedMsg) tea.Cmd {
	where := ""
	if msg.where != "" {
		where = " " + msg.where
	}
	switch {
	case errors.Is(msg.err, errGitSlow):
		m.sessionReply(msg.command, i18n.T("Could not fork. ")+i18n.F("git took longer than %s in this folder. Try again: %s", forkLimit, msg.command), true)
	case msg.err != nil:
		m.sessionReply(msg.command, i18n.T("Could not fork. ")+m.errText(msg.err, msg.command), true)
	case msg.prompted:
		m.sessionReply(msg.command, i18n.F("Copy running in the background: %s (%s). You stay here; onlybash attach %s opens it.%s", msg.title, msg.id, msg.id, where), false)
	default:
		m.sessionReply(msg.command, i18n.F("Copy waiting in the background: %s (%s). You stay here; onlybash attach %s opens it for its first prompt.%s", msg.title, msg.id, msg.id, where), false)
	}
	return m.loadHub(true)
}

var nothingToGive = i18n.Mark("There is no conversation to give along yet: send a message first.")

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
		m.sessionReply("/subtask", i18n.T("Usage: /subtask <task>. A subagent that has this conversation works on it while you go on."), true)
		return nil
	case m.sessionID == "" || m.opts.Client == nil:
		m.sessionReply("/subtask "+task, i18n.Look(nothingToGive), true)
		return nil
	}
	c, id := m.opts.Client, m.sessionID
	out := subtaskMsg{command: "/subtask " + task, title: titleFromPrompt(task), conv: id}
	opened := m.tellOpened()
	return func() tea.Msg {
		if opened != nil { // it runs with the flags of a prompt, and there may be none yet
			opened()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out.sub, out.err = c.Subtask(ctx, id, task, out.title)
		return out
	}
}

func (m *model) subtaskStarted(msg *subtaskMsg) tea.Cmd {
	if msg.err != nil {
		text := i18n.T("Could not start it. ") + m.errText(msg.err, msg.command)
		if client.IsConflict(msg.err) && strings.Contains(msg.err.Error(), "there is no conversation yet") {
			text = i18n.Look(nothingToGive)
		}
		m.sessionReply(msg.command, text, true)
		return nil
	}
	m.sessionReply(msg.command, i18n.T("A subagent with this conversation works on it. Its answer comes back here."), false)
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
