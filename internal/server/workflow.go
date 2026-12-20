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

// startWorkflows creates the workflow driver when workflows are enabled
// and takes over the runs no live daemon owns (022 §3).
func (s *Server) startWorkflows(ctx context.Context) {
	if !goalFlowEnabled() {
		return
	}
	s.workflows = workflow.NewDriver(workflowHost{s}, workflow.Options{
		Store: s.Store,
		Owner: s.Config.MachineID + "/" + core.NewID("drv_"),
	})
	if n, err := s.workflows.Recover(ctx); err != nil {
		s.Logger.Warn("workflow: recover runs", "err", err)
	} else if n > 0 {
		s.Logger.Info("workflow: resumed runs", "count", n)
	}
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
	if _, err := s.Store.GetTask(ctx, taskID); err == nil {
		return nil // submitted before (a resumed run): never twice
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

func (h workflowHost) TaskExists(ctx context.Context, taskID string) bool {
	_, err := h.s.Store.GetTask(ctx, taskID)
	return err == nil
}

// readOnlyWorkflowTools do not make an attempt "working" (023 §2).
var readOnlyWorkflowTools = map[string]bool{"list_goals": true}

func (h workflowHost) ToolsRan(ctx context.Context, taskID string) int {
	evs, err := h.s.Store.ListEvents(ctx, taskID, 0, 0)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range evs {
		if e.Type != "tool.end" {
			continue
		}
		if name, _ := e.Data["tool"].(string); readOnlyWorkflowTools[name] {
			continue
		}
		n++
	}
	return n
}

// Ask records a question for the session's person, as ask_user_question
// does, and waits for the answer: the give-up question (023 §4).
func (h workflowHost) Ask(ctx context.Context, sessionID, taskID string, q core.Question) (string, error) {
	st := h.s.Store
	apr := &core.Approval{
		ID: core.NewID(core.PrefixApproval), TaskID: taskID, SessionID: sessionID, Action: "ask_user_question",
		Detail: q.Question, Kind: core.ApprovalKindQuestion, Questions: []core.Question{q},
		State: core.ApprovalPending, RequestedAt: core.Now(),
	}
	if err := st.CreateApproval(context.WithoutCancel(ctx), apr); err != nil {
		return "", err
	}
	_ = st.AppendEvent(context.WithoutCancel(ctx), &core.Event{ID: core.NewID(core.PrefixEvent), TaskID: taskID, SessionID: sessionID,
		Type: "question.asked", At: core.Now(), Data: map[string]any{"approval_id": apr.ID, "questions": []core.Question{q}}})
	answers, err := waitForAnswers(ctx, st, apr.ID)
	if err != nil {
		if ctx.Err() != nil {
			// Unanswered: expire it so no client keeps showing it.
			if a, gerr := st.GetApproval(context.WithoutCancel(ctx), apr.ID); gerr == nil && a.State == core.ApprovalPending {
				_ = st.DecideApproval(context.WithoutCancel(ctx), apr.ID, string(core.ApprovalExpired), "goal-flow", core.Now())
			}
		}
		return "", nil
	}
	if v, ok := answers[q.Question]; ok {
		return v, nil
	}
	for _, v := range answers {
		return v, nil
	}
	return "", nil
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
