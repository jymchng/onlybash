package server

import (
	"context"
	"fmt"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/workflow"
	_ "github.com/jymchng/onlybash/internal/workflow/goalflow" // registers goal_flow
)

// metaModeCeiling carries a phase's permission-mode ceiling from the
// workflow driver to the executor (PRD-018).
const metaModeCeiling = "workflow_mode_ceiling"

// goalFlowEnabled: goal-flow is experimental until its API and TUI ship
// (PRDs 024, 025); ONLYBASH_EXPERIMENTAL_GOAL_FLOW turns the driver on.
func goalFlowEnabled() bool {
	return envvar.Truthy("ONLYBASH_EXPERIMENTAL_GOAL_FLOW")
}

// startWorkflows creates the workflow driver when workflows are enabled.
func (s *Server) startWorkflows() {
	if !goalFlowEnabled() {
		return
	}
	s.workflows = workflow.NewDriver(workflowHost{s}, workflow.Options{})
	s.closers = append(s.closers, func() error { s.workflows.Close(); return nil })
}

// Workflows is the workflow driver, nil when workflows are off.
func (s *Server) Workflows() *workflow.Driver { return s.workflows }

// workflowHost runs phase tasks for the driver through the same path as a
// task submitted on the session.
type workflowHost struct{ s *Server }

// carriedKeys are the session's per-task settings a phase task inherits
// from the session's newest task, as a typed prompt would send them.
var carriedKeys = []string{ProjectDirKey, "add_dirs", "setting_sources", "worktree", "worktree_branch",
	"mcp_config", "strict_mcp_config", "settings", "tools", "disable_skills", "bare"}

func (h workflowHost) SubmitTask(ctx context.Context, sessionID, taskID string, spec workflow.PhaseSpec, meta map[string]string) error {
	s := h.s
	sess, err := s.Store.GetSession(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("load session %s: %w", sessionID, err)
	}
	ag, err := s.Store.GetAgent(ctx, sess.AgentID)
	if err != nil {
		return fmt.Errorf("load agent %s: %w", sess.AgentID, err)
	}
	last := newestTopLevelTask(ctx, s.Store, sessionID)
	exec := ag.Execution
	md := map[string]string{}
	if last != nil {
		if last.Execution.Mode != "" {
			exec = last.Execution
		}
		for _, k := range carriedKeys {
			if v := last.Metadata[k]; v != "" {
				md[k] = v
			}
		}
	}
	for k, v := range meta {
		md[k] = v
	}
	md["append_system_prompt"] = spec.SystemPrompt
	// Phases may ask the person (ask_user_question); with nobody attached
	// the question waits in the hub, as any background question does.
	md[InteractiveKey] = "true"
	if spec.ModeCeiling != "" {
		md[metaModeCeiling] = string(spec.ModeCeiling)
	}
	if spec.MaxTurns > 0 {
		exec.MaxTurns = spec.MaxTurns
	}
	t := &core.Task{
		ID: taskID, AgentID: ag.ID, SessionID: sessionID, State: core.TaskCreated,
		Input: spec.Input, Execution: exec, Metadata: md, CreatedAt: core.Now(), Version: 1,
	}
	accepted, err := t.State.TransitionTo(core.TaskAccepted)
	if err != nil {
		return err
	}
	t.State, t.AcceptedAt = accepted, nowPtr()
	if err := s.Store.CreateTask(ctx, t); err != nil {
		return fmt.Errorf("create phase task: %w", err)
	}
	if s.executor.onChange != nil {
		s.executor.onChange(api.Notification{Type: "task.changed", TaskID: t.ID, SessionID: t.SessionID, AgentID: t.AgentID, State: string(t.State)})
	}
	return s.executor.Run(context.WithoutCancel(ctx), t.ID)
}

func (h workflowHost) CancelTask(_ context.Context, taskID string) {
	h.s.executor.Cancel(taskID)
}

func (h workflowHost) TaskOutcome(ctx context.Context, taskID string) (core.TaskState, string, bool) {
	t, err := h.s.Store.GetTask(ctx, taskID)
	if err != nil || !t.State.Terminal() {
		return "", "", false
	}
	return t.State, t.Error, true
}

// newestTopLevelTask is the session's newest task that is not a subagent's.
func newestTopLevelTask(ctx context.Context, st store.Store, sessionID string) *core.Task {
	tasks, err := st.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil {
		return nil
	}
	var last *core.Task
	for _, t := range tasks {
		if t.ParentTaskID != "" {
			continue
		}
		if last == nil || t.CreatedAt.After(last.CreatedAt) {
			last = t
		}
	}
	return last
}
