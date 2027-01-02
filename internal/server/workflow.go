package server

import (
	"context"
	"slices"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/workflow"
	"github.com/jymchng/onlybash/internal/workflow/goalflow"
)

// metaModeCeiling carries a phase's permission-mode ceiling from the
// workflow driver to the executor (PRD-018).
const metaModeCeiling = "workflow_mode_ceiling"

// metaPhaseModel carries a phase's model (PhaseSpec.Model) to the executor.
const metaPhaseModel = "workflow_phase_model"

// metaHeadless in a run's settings marks a run nobody attends (onlybash -p
// --goal-max): its phases are not offered ask_user_question (PRD-026).
const metaHeadless = workflow.SettingNoWait

// startWorkflows creates the workflow driver
// and takes over the runs no live daemon owns (022 §3).
func (s *Server) startWorkflows(ctx context.Context) {
	ev := &workflowEvents{s: s, last: map[string]*goalflow.Context{}}
	s.workflows = workflow.NewDriver(workflowHost{s}, workflow.Options{
		Store: s.Store,
		Stops: s.stopNotes(),
		Owner: s.Config.MachineID + "/" + core.NewID("drv_"),
		OnChange: func(run *core.WorkflowRun, event string) {
			ev.onChange(run, event)
			if run.State.Terminal() {
				s.turns.poke(run.SessionID)
			}
		},
		OnEvent: ev.onEvent,
	})
	s.API.SetWorkflows(workflowService{s})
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
// from the person's newest turn, as a typed prompt would send them. What a
// program of the agent sent meanwhile has flags of its own.
var carriedKeys = []string{ProjectDirKey, SettingsDirKey, sandboxDirsKey, "add_dirs", "setting_sources", "worktree", "worktree_branch",
	"mcp_config", "strict_mcp_config", "plugin_dirs", ChannelsKey, "settings", agentsKey, "tools", "disable_skills", "bare",
	"allowed_tools", "disallowed_tools", disallowedFromKey, RequireHooksKey, runtime.UnattendedKey, runtime.SkipMountedRmKey,
	safeModeKey, betasKey, "thinking", promptsKey, runtime.SubagentPromptKey, runtime.MovedSectionsKey, mainAgentWas, runtime.RestrictedKey, core.MetaSkillsGrantNothing}

func (h workflowHost) SubmitTask(ctx context.Context, sessionID, taskID string, spec workflow.PhaseSpec, meta map[string]string) error {
	s := h.s
	sess, err := s.Store.GetSession(ctx, sessionID)
	if err != nil {
		return errs.Errorf("load session %s: %w", sessionID, err)
	}
	ag, err := s.Store.GetAgent(ctx, sess.AgentID)
	if err != nil {
		return errs.Errorf("load agent %s: %w", sess.AgentID, err)
	}
	tasks, err := s.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	if err != nil {
		return errs.Errorf("read the turns of session %s: %w", sessionID, err)
	}
	newest := newestTopLevelTask(ctx, s.Store, sessionID)
	last, kept, printed, err := standing(clientTask(tasks), tasks)
	if err != nil {
		return err
	}
	exec := ag.Execution
	md := map[string]string{}
	run, runErr := s.workflows.Get(meta[core.MetaWorkflowRunID])
	// The start is the person's newest word until they type a prompt; a run of
	// -p since then only takes away.
	started := runErr == nil && startedSince(run, kept)
	if started {
		for _, k := range carriedKeys {
			if v := run.Settings[k]; v != "" {
				md[k] = v
			}
		}
		if printed != nil && !startedSince(run, printed) {
			if err := forbidToo(md, printed.Metadata); err != nil {
				return err
			}
		}
	}
	if last != nil {
		if last.Execution.Mode != "" {
			exec = last.Execution
		}
		if !started {
			for _, k := range carriedKeys {
				if v := last.Metadata[k]; v != "" {
					md[k] = v
				}
			}
		}
	}
	if runErr == nil && run.Settings[NoSpendingKey] == "true" {
		md[NoSpendingKey] = "true" // also when the run works on a copied conversation
	}
	if runErr == nil && (newest == nil || newest.Metadata[core.MetaWorkflowRunID] != run.ID) {
		if v := run.Settings[SessionStartKey]; v != "" { // its first phase
			md[SessionStartKey] = v
		}
	}
	for k, v := range meta {
		md[k] = v
	}
	md["append_system_prompt"] = spec.SystemPrompt
	// Phases may ask the person (ask_user_question); with nobody attached
	// the question waits in the hub, as any background question does. A
	// print-mode run has nobody at all: its phases record assumptions.
	if runErr == nil && run.Settings[metaHeadless] == "true" {
		delete(md, InteractiveKey)
		md["no_approval_queue"] = "true" // refuse with the reason, never park
	} else {
		md[InteractiveKey] = "true"
	}
	if spec.Model != "" {
		md[metaPhaseModel] = spec.Model
	}
	if spec.ModeCeiling != "" {
		md[metaModeCeiling] = string(spec.ModeCeiling)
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
	unlock := s.turns.lock(sessionID)
	err = s.Store.CreateTask(ctx, t)
	unlock()
	if err != nil {
		return errs.Errorf("create phase task: %w", err)
	}
	if s.executor.onChange != nil {
		s.executor.onChange(api.Notification{Type: "task.changed", TaskID: t.ID, SessionID: t.SessionID, AgentID: t.AgentID, State: string(t.State)})
	}
	return s.executor.start(context.WithoutCancel(ctx), t)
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

// Failure reads from the task's last event why its provider gave no answer.
func (h workflowHost) Failure(ctx context.Context, taskID string) (failure string, retryAt time.Time) {
	evs, err := h.s.Store.ListEvents(ctx, taskID, 0, 0)
	if err != nil {
		return "", retryAt
	}
	for _, e := range slices.Backward(evs) {
		// The runtime's event says it; the executor's own comes after it.
		if failure, _ = e.Data["failure"].(string); e.Type == "task.failed" && failure != "" {
			at, _ := e.Data["retry_at"].(string)
			retryAt, _ = time.Parse(time.RFC3339, at)
			return failure, retryAt
		}
	}
	return "", retryAt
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
	h.expireOld(ctx, taskID, q.Question)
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
	// The phase task has ended, so its followers no longer read its
	// stream: the run's own stream carries the question too (PRD-025 §6).
	if t, err := st.GetTask(context.WithoutCancel(ctx), taskID); err == nil && t.Metadata[core.MetaWorkflowRunID] != "" {
		runID := t.Metadata[core.MetaWorkflowRunID]
		_ = st.AppendEvent(context.WithoutCancel(ctx), &core.Event{ID: core.NewID(core.PrefixEvent), TaskID: runID, SessionID: sessionID,
			Type: "question.asked", At: core.Now(), Data: map[string]any{"approval_id": apr.ID, "questions": []core.Question{q},
				"workflow_run_id": runID, "phase_task_id": taskID}})
		if h.s.API != nil {
			h.s.API.PublishNotification(api.Notification{Type: "session.changed", SessionID: sessionID, TaskID: runID})
		}
	}
	answers, err := waitForAnswers(ctx, st, nil, apr.ID, 0)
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

// expireOld ends the same question of a daemon that was killed: nobody waits
// for its answer, and two would stand there.
func (h workflowHost) expireOld(ctx context.Context, taskID, question string) {
	ctx = context.WithoutCancel(ctx)
	old, err := h.s.Store.ListApprovals(ctx, taskID, core.ApprovalPending)
	if err != nil {
		return
	}
	for _, a := range old {
		if a.Kind == core.ApprovalKindQuestion && a.Detail == question {
			_ = h.s.Store.DecideApproval(ctx, a.ID, string(core.ApprovalExpired), "goal-flow", core.Now())
		}
	}
}

// lastOfClient is the session's newest turn whose flags hold for the session.
func lastOfClient(ctx context.Context, st store.Store, sessionID string) *core.Task {
	tasks, err := st.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	if err != nil {
		return nil
	}
	return clientTask(tasks)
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
