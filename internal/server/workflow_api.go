package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/workflow"
	"github.com/jymchng/onlybash/internal/workflow/goalflow"
)

// workflowEvents turns the driver's change notices into the run's
// workflow.* and goal.* events (PRD-024 §2), appended to the run's own
// event stream (task id = run id) after the change was saved: the driver
// calls OnChange after its save, under the run lock, so one run's events
// are in order.
type workflowEvents struct {
	s    *Server
	mu   sync.Mutex
	last map[string]*goalflow.Context
}

func (e *workflowEvents) onChange(run *core.WorkflowRun, event string) {
	c, err := goalflow.Decode(run.Context)
	if err != nil {
		return
	}
	e.mu.Lock()
	prev, seen := e.last[run.ID]
	if run.State.Terminal() {
		delete(e.last, run.ID)
	} else {
		e.last[run.ID] = c
	}
	e.mu.Unlock()
	var evs []goalflow.Event
	switch {
	case event == "workflow.started":
		evs = append(evs, goalflow.Event{Type: event, Data: map[string]any{"intent": bound(run.Intent), "start_phase": run.Phase}})
		evs = append(evs, goalflow.Diff(nil, c)...)
	case seen:
		evs = goalflow.Diff(prev, c)
	}
	switch event {
	case "workflow.started", "workflow.saved":
	case "workflow.phase":
		d := goalflow.PhaseInfo(c)
		d["phase"], d["phase_iteration"], d["attempt"], d["task_id"] = run.Phase, run.PhaseIter, run.Attempt, run.PhaseTaskID
		evs = append(evs, goalflow.Event{Type: event, Data: d})
	case "workflow.completed", "workflow.failed":
		d := goalflow.Outcome(c)
		d["phase_tasks"] = len(run.PhaseTasks)
		if event == "workflow.failed" {
			d["reason"] = run.PauseReason
		}
		evs = append(evs, goalflow.Event{Type: event, Data: d})
	case "workflow.gave_up":
		evs = append(evs, goalflow.Event{Type: event, Data: map[string]any{"phase": run.Phase, "reason": goalflow.Outcome(c)["fail_reason"], "asked": true}})
	case "workflow.paused", "workflow.resumed", "workflow.cancelled":
		d := map[string]any{"reason": run.PauseReason, "phase": run.Phase}
		if run.PauseDetail != "" {
			d["detail"] = run.PauseDetail
		}
		if run.ResumeAt != nil {
			d["resume_at"] = run.ResumeAt.UTC().Format(time.RFC3339)
		}
		evs = append(evs, goalflow.Event{Type: event, Data: d})
	}
	if len(evs) == 0 {
		return
	}
	e.publish(run, evs)
}

// onEvent appends an event of the workflow's own (goal.check_started).
func (e *workflowEvents) onEvent(run *core.WorkflowRun, event string, data map[string]any) {
	e.publish(run, []goalflow.Event{{Type: event, Data: data}})
}

func (e *workflowEvents) publish(run *core.WorkflowRun, evs []goalflow.Event) {
	ctx := context.Background()
	for _, ev := range evs {
		ev.Data["workflow_run_id"], ev.Data["workflow"], ev.Data["state"] = run.ID, run.Workflow, string(run.State)
		_ = e.s.Store.AppendEvent(ctx, &core.Event{ID: core.NewID(core.PrefixEvent), TaskID: run.ID, SessionID: run.SessionID,
			Type: ev.Type, Data: ev.Data, At: core.Now()})
	}
	if e.s.API != nil {
		e.s.API.PublishNotification(api.Notification{Type: "session.changed", SessionID: run.SessionID, TaskID: run.ID, State: string(run.State)})
	}
}

// workflowStatus is the control socket's summary of a run.
func workflowStatus(run *core.WorkflowRun) *ctlsock.WorkflowStatus {
	st := &ctlsock.WorkflowStatus{RunID: run.ID, Workflow: run.Workflow, State: string(run.State), PauseReason: run.PauseReason,
		Intent: bound(run.Intent), Phase: run.Phase, Attempt: run.Attempt}
	if c, err := goalflow.Decode(run.Context); err == nil {
		st.GoalCount = c.Goals.Live()
		st.Verified = c.Goals.Counts()[goalflow.GoalVerified]
		if info := goalflow.PhaseInfo(c); info["goal_index"] != nil {
			st.GoalIndex = info["goal_index"].(int) + 1
		}
	}
	return st
}

func bound(s string) string {
	if len(s) <= goalflow.EventTextLimit {
		return s
	}
	return strings.ToValidUTF8(s[:goalflow.EventTextLimit], "") + "…"
}

// workflowService backs the workflow-run routes with the driver.
type workflowService struct{ s *Server }

var workflowInfo = map[string]api.WorkflowInfo{
	goalflow.Name: {Name: goalflow.Name, Description: "Clarify, decide goals, then implement and verify each goal in turn, and summarize",
		Phases: []string{"clarify", "decide_goals", "implement_goal", "verify_goal", "summarize"}},
}

func (w workflowService) Catalog() []api.WorkflowInfo {
	var out []api.WorkflowInfo
	for _, n := range workflow.Names() {
		info, ok := workflowInfo[n]
		if !ok {
			info = api.WorkflowInfo{Name: n}
		}
		out = append(out, info)
	}
	return out
}

// workflowErr maps driver and goal-list errors to the API's.
func workflowErr(err error) error {
	var merr *goalflow.MutationError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, workflow.ErrRunActive):
		return api.NewError(http.StatusConflict, "workflow_run_active", "a workflow run is already active on this session")
	case errors.Is(err, workflow.ErrUnknownWorkflow):
		return api.NewError(http.StatusNotFound, "unknown_workflow", err.Error())
	case errors.Is(err, workflow.ErrNotFound), errors.Is(err, store.ErrNotFound):
		return api.NewError(http.StatusNotFound, "not_found", "workflow run not found")
	case errors.Is(err, workflow.ErrBadState):
		return api.NewError(http.StatusConflict, "workflow_run_state", err.Error())
	case errors.Is(err, workflow.ErrOwnerConflict):
		return api.NewError(http.StatusConflict, "goal_owner_conflict", err.Error())
	case errors.Is(err, goalflow.ErrStaleRevision):
		return api.NewError(http.StatusConflict, "revision_conflict", err.Error())
	case errors.Is(err, goalflow.ErrRunFinished):
		return api.NewError(http.StatusConflict, "workflow_run_finished", err.Error())
	case errors.As(err, &merr):
		status := http.StatusBadRequest
		switch merr.Code {
		case "terminal", "already_requested", "active_bring_forward", "no_alternative", "goal_owner_conflict", "phase_control_unavailable_phase":
			status = http.StatusConflict
		case "goal_store_unavailable":
			status = http.StatusServiceUnavailable
		}
		msg := merr.Msg
		if merr.Fix != "" {
			msg += " " + merr.Fix
		}
		return api.NewError(status, merr.Code, msg)
	}
	return err
}

func (w workflowService) Start(ctx context.Context, sessionID string, req api.StartWorkflowRequest) (*core.WorkflowRun, error) {
	if cfg := w.s.Config; cfg != nil && cfg.GoalFlow.Disabled {
		// ONLYBASH_DISABLE_GOAL_FLOW: existing runs stay readable (PRD-026).
		return nil, api.NewError(http.StatusForbidden, "goal_flow_disabled", "goal-max is disabled on this server (ONLYBASH_DISABLE_GOAL_FLOW)")
	}
	if _, err := w.s.Store.GetSession(ctx, sessionID); err != nil {
		return nil, err
	}
	active := false
	for _, r := range w.s.workflows.List(sessionID) {
		if !r.State.Terminal() {
			active = true
			break
		}
	}
	if !active {
		w.s.modes.ClearCeilingOverride(sessionID)
	}
	opts := workflow.StartOptions{SkipClarify: req.SkipClarify, Settings: req.Settings}
	for i, g := range req.Goals {
		opts.Goals = append(opts.Goals, g.Text)
		if g.Check != nil {
			if opts.Checks == nil {
				opts.Checks = map[int]workflow.Check{}
			}
			opts.Checks[i] = *goalCheck(g.Check)
		}
	}
	if cfg := w.s.Config; cfg != nil {
		// Settings goalFlow (PRD-026).
		gf := cfg.GoalFlow
		opts.SkipClarify = opts.SkipClarify || gf.SkipClarify
		opts.MaxPhaseAttempts, opts.Models = gf.MaxPhaseAttempts, gf.Models
		opts.Limits = workflow.GoalLimits{MaxGoals: gf.MaxGoals, MaxGoalText: gf.MaxGoalTextChars, MaxReason: gf.MaxReasonChars, MaxReceipts: gf.MaxReceipts}
	}
	run, err := w.s.workflows.Start(ctx, sessionID, req.Workflow, req.Intent, opts)
	var merr *goalflow.MutationError
	if errors.As(err, &merr) {
		return nil, api.NewError(http.StatusBadRequest, merr.Code, merr.Msg)
	}
	return run, workflowErr(err)
}

func goalCheck(c *api.GoalCheck) *workflow.Check {
	if c == nil {
		return nil
	}
	return &workflow.Check{Command: c.Command, TimeoutSeconds: c.TimeoutSeconds}
}

func (w workflowService) List(ctx context.Context, sessionID string, states []core.WorkflowRunState) ([]*core.WorkflowRun, error) {
	runs := w.s.workflows.List(sessionID)
	out := runs[:0:0]
	for _, r := range runs {
		if len(states) == 0 || containsState(states, r.State) {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func containsState(states []core.WorkflowRunState, s core.WorkflowRunState) bool {
	for _, x := range states {
		if x == s {
			return true
		}
	}
	return false
}

func (w workflowService) Get(ctx context.Context, runID string) (*core.WorkflowRun, error) {
	run, err := w.s.workflows.Get(runID)
	return run, workflowErr(err)
}

func (w workflowService) Pause(ctx context.Context, runID, reason string) (*core.WorkflowRun, error) {
	if run, err := w.s.workflows.Get(runID); err == nil && run.Settings["no_session_persistence"] == "true" {
		return nil, api.NewError(http.StatusConflict, "workflow_run_not_kept",
			"this run was started with --no-session-persistence: it is deleted when it stops, so it cannot be paused and resumed; cancel it instead")
	}
	run, err := w.s.workflows.Pause(ctx, runID, reason)
	return run, workflowErr(err)
}

func (w workflowService) Resume(ctx context.Context, runID string) (*core.WorkflowRun, error) {
	run, err := w.s.workflows.Resume(ctx, runID)
	return run, workflowErr(err)
}

func (w workflowService) Cancel(ctx context.Context, runID string) (*core.WorkflowRun, error) {
	run, err := w.s.workflows.Cancel(ctx, runID)
	return run, workflowErr(err)
}

// goalsBody is GET …/goals.
func goalsBody(c *goalflow.Context, receipts bool) map[string]any {
	l := c.Goals
	goals := l.Goals
	if goals == nil {
		goals = []goalflow.Goal{}
	}
	body := map[string]any{"revision": l.Revision, "active_goal_id": l.ActiveID, "goals": goals, "phase": string(c.State)}
	if receipts {
		body["receipts"] = l.Receipts
	}
	return body
}

func (w workflowService) context(runID string) (*goalflow.Context, error) {
	var c *goalflow.Context
	err := w.s.workflows.WithRun(runID, func(inst workflow.Instance) error {
		f, ok := inst.(*goalflow.Flow)
		if !ok {
			return api.NewError(http.StatusConflict, "not_goal_flow", "this workflow run has no goal list")
		}
		ctx := f.Context()
		c = &ctx
		return nil
	})
	if errors.Is(err, workflow.ErrNotFound) {
		// Finished, or driven by another daemon: read the stored record.
		run, gerr := w.s.workflows.Get(runID)
		if gerr != nil {
			return nil, workflowErr(gerr)
		}
		return goalflow.Decode(run.Context)
	}
	return c, workflowErr(err)
}

func (w workflowService) Goals(ctx context.Context, runID string) (int64, any, error) {
	c, err := w.context(runID)
	if err != nil {
		return 0, nil, err
	}
	return c.Goals.Revision, goalsBody(c, true), nil
}

func (w workflowService) GoalOp(ctx context.Context, runID string, op api.GoalOp) (int64, any, error) {
	var (
		rev       int64
		body      map[string]any
		requested bool
	)
	err := w.s.workflows.WithRun(runID, func(inst workflow.Instance) error {
		f, ok := inst.(*goalflow.Flow)
		if !ok {
			return api.NewError(http.StatusConflict, "not_goal_flow", "this workflow run has no goal list")
		}
		ifMatch := op.IfMatch
		var (
			rcpt *goalflow.MutationReceipt
			err  error
		)
		switch op.Op {
		case "add":
			rcpt, err = f.AddGoalWithCheck(op.Text, op.Index, goalCheck(op.Check), &ifMatch)
		case "edit":
			rcpt, err = f.EditGoal(op.GoalID, op.Text, &ifMatch)
		case "check_set":
			rcpt, err = f.SetCheck(op.GoalID, op.Check.Command, op.Check.TimeoutSeconds, &ifMatch)
		case "check_cleared":
			rcpt, err = f.ClearCheck(op.GoalID, &ifMatch)
		case "move":
			rcpt, err = f.MoveGoal(op.GoalID, *op.Index, &ifMatch)
		default:
			reason := op.Reason
			if strings.TrimSpace(reason) == "" {
				reason = "by the person"
			}
			var res *goalflow.ControlResult
			res, err = f.Control(op.Op, op.GoalID, reason, &ifMatch)
			if res != nil {
				rcpt, requested = res.Receipt, res.Requested
			}
		}
		if err != nil {
			return err
		}
		c := f.Context()
		rev = c.Goals.Revision
		body = goalsBody(&c, false)
		body["receipt"] = rcpt
		body["requested"] = requested
		if rcpt != nil {
			if i := c.Goals.Index(rcpt.GoalID); i >= 0 {
				body["goal"] = c.Goals.Goals[i]
			}
		}
		return nil
	})
	if errors.Is(err, workflow.ErrNotFound) {
		if _, gerr := w.s.workflows.Get(runID); gerr == nil {
			return 0, nil, api.NewError(http.StatusConflict, "workflow_run_finished", "the workflow run is finished or driven by another daemon")
		}
	}
	if err != nil {
		return 0, nil, workflowErr(err)
	}
	if requested {
		// A control of the active goal applies at the boundary: end the
		// running phase turn now (021 §5).
		w.s.workflows.CancelPhase(ctx, runID)
	} else if run, err := w.s.workflows.Get(runID); err == nil && run.PhaseTaskID != "" && w.s.shells != nil {
		// The running phase turn reads the change at its next tool
		// boundary, as a message typed during a turn (027 S7).
		if rc, _ := body["receipt"].(*goalflow.MutationReceipt); rc != nil {
			note := fmt.Sprintf("[goal-flow] The person changed the goal list (revision %d): %s %s. Call list_goals to see it; carry on with the current goal unless it changed.",
				rev, rc.Operation, rc.GoalID)
			w.s.shells.PostUserMessage(run.SessionID, goalNote(note))
		}
	}
	return rev, body, nil
}

// goalNote is a note to the running phase turn. When that turn ends without
// reading it, the next one finds it in the conversation; it asks for no answer.
func goalNote(text string) runtime.UserMessage {
	return runtime.UserMessage{ID: core.NewID("msg_"), Text: text, NotTyped: true, Keep: true}
}
