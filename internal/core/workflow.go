package core

import (
	"encoding/json"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// WorkflowRunState is the lifecycle of a workflow run (PRD-018). A failed
// run is a paused run whose reason is a failure: it can be resumed, as
// agenthicc keeps a run that gave up.
type WorkflowRunState string

const (
	WorkflowRunning   WorkflowRunState = "running"
	WorkflowPaused    WorkflowRunState = "paused"
	WorkflowCompleted WorkflowRunState = "completed"
	WorkflowFailed    WorkflowRunState = "failed"
	WorkflowCancelled WorkflowRunState = "cancelled"
)

var workflowEdges = map[WorkflowRunState][]WorkflowRunState{
	WorkflowRunning: {WorkflowPaused, WorkflowCompleted, WorkflowFailed, WorkflowCancelled},
	WorkflowPaused:  {WorkflowRunning, WorkflowCancelled},
	WorkflowFailed:  {WorkflowRunning, WorkflowCancelled},
}

// Valid reports whether s is a known state.
func (s WorkflowRunState) Valid() bool {
	switch s {
	case WorkflowRunning, WorkflowPaused, WorkflowCompleted, WorkflowFailed, WorkflowCancelled:
		return true
	}
	return false
}

// Terminal reports whether no transition leaves s.
//
//go:noinline
func (s WorkflowRunState) Terminal() bool {
	return s == WorkflowCompleted || s == WorkflowCancelled
}

// TransitionTo validates s → next; it is the only way a run's state changes.
func (s WorkflowRunState) TransitionTo(next WorkflowRunState) (WorkflowRunState, error) {
	if !next.Valid() {
		return s, errs.Errorf("%w: unknown workflow state %q", ErrInvalidTransition, next)
	}
	for _, to := range workflowEdges[s] {
		if to == next {
			return next, nil
		}
	}
	return s, errs.Errorf("%w: workflow %s -> %s", ErrInvalidTransition, s, next)
}

// WorkflowRun is one run of a workflow on a session: phases run as tasks on
// that session (PRD-018). Context is the workflow's own operational state
// (for goal_flow, its phase and goal list), never written into the
// transcript.
type WorkflowRun struct {
	ID          string           `json:"workflow_run_id"`
	Workflow    string           `json:"workflow"`
	SessionID   string           `json:"session_id"`
	State       WorkflowRunState `json:"state"`
	PauseReason string           `json:"pause_reason,omitempty"` // person|cancelled|gave_up|rate_limited|provider_away|provider_refused|error|daemon_stopped
	// PauseDetail is what the provider said. ResumeAt is when a run that waits
	// for it goes on by itself, Waits how often it did so in a row.
	PauseDetail string     `json:"pause_detail,omitempty"`
	ResumeAt    *time.Time `json:"resume_at,omitempty"`
	Waits       int        `json:"waits,omitempty"`
	Intent      string     `json:"intent"`
	Phase       string     `json:"phase"`
	PhaseIter   int        `json:"phase_iteration"`
	Attempt     int        `json:"attempt"`
	// PhaseTaskID is the phase task running now, if any.
	PhaseTaskID string `json:"phase_task_id,omitempty"`
	// PhaseTaskIter is the phase iteration PhaseTaskID was submitted for:
	// on resume, a context that moved past it saved its transition (022).
	PhaseTaskIter int             `json:"phase_task_iteration,omitempty"`
	PhaseTasks    []string        `json:"phase_task_ids,omitempty"`
	Context       json.RawMessage `json:"context,omitempty"`
	// Settings are the per-task settings the starting client sent, used by
	// phase tasks when the session has no task to copy them from.
	Settings    map[string]string `json:"settings,omitempty"`
	Owner       string            `json:"owner,omitempty"`
	LeaseExpiry time.Time         `json:"lease_expiry,omitempty"`
	Version     int64             `json:"version"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
	FinishedAt  *time.Time        `json:"finished_at,omitempty"`
	// Unsaved says for a person that the run is stopped but that this could not
	// be stored yet. Only the answer to a stop has it.
	Unsaved string `json:"unsaved,omitempty"`
}

// Clone is a deep copy.
//
//go:noinline
func (r *WorkflowRun) Clone() *WorkflowRun {
	if r == nil {
		return nil
	}
	c := *r
	c.PhaseTasks = append([]string(nil), r.PhaseTasks...)
	if r.Settings != nil {
		c.Settings = make(map[string]string, len(r.Settings))
		for k, v := range r.Settings {
			c.Settings[k] = v
		}
	}
	c.Context = append(json.RawMessage(nil), r.Context...)
	if r.ResumeAt != nil {
		t := *r.ResumeAt
		c.ResumeAt = &t
	}
	if r.FinishedAt != nil {
		t := *r.FinishedAt
		c.FinishedAt = &t
	}
	return &c
}

// Task metadata labelling a workflow phase task (read-only for clients).
const (
	MetaWorkflowRunID   = "workflow_run_id"
	MetaWorkflowPhase   = "workflow_phase"
	MetaWorkflowAttempt = "workflow_attempt"
)

// permissionRank orders modes from most to least restrictive, for
// narrowing (PRD-018): plan < dontAsk < manual < acceptEdits < auto <
// bypassPermissions. dontAsk refuses what manual asks about.
var permissionRank = map[PermissionMode]int{
	PermPlan: 0, PermDontAsk: 1, PermManual: 2, PermAcceptEdits: 3, PermAuto: 4, PermBypass: 5,
}

// NarrowPermissionMode returns the more restrictive of m and ceiling; an
// empty ceiling leaves m unchanged.
//
//go:noinline
func NarrowPermissionMode(m, ceiling PermissionMode) PermissionMode {
	if ceiling == "" {
		return m
	}
	rm, ok1 := permissionRank[m]
	rc, ok2 := permissionRank[ceiling]
	if !ok2 {
		return m
	}
	if !ok1 || rc < rm {
		return ceiling
	}
	return m
}

// ClockTime is t for a line on the screen: the time, with the day when it is
// more than half a day away.
func ClockTime(t, now time.Time) string {
	if t.Sub(now).Abs() > 12*time.Hour {
		return t.Local().Format("Mon Jan 2 15:04")
	}
	return t.Local().Format("15:04")
}
