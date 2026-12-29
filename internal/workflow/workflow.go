// Package workflow runs workflows on sessions (PRD-018): a workflow is a
// sequence of phases, and each phase is one ordinary task on the session,
// carrying extra turn tools the workflow implements. The runtime stays
// workflow-agnostic; it only learns about turn tools.
//
// Workflows are Go code registered here; goal_flow (package goalflow) is
// the first. The driver owns one goroutine per active run and keeps
// running when no client is attached.
package workflow

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// PhaseSpec is what to run for a phase: one task on the session.
type PhaseSpec struct {
	// Labels are extra task metadata for clients (the hub's "goal 3/7").
	Labels map[string]string
	Phase  string
	// Input is the task's opening message.
	Input string
	// SystemPrompt travels in the task's append_system_prompt.
	SystemPrompt string
	// ModeCeiling narrows the session's permission mode for this phase
	// unless the person changed the session's mode during the active
	// workflow (empty: the session's mode).
	ModeCeiling core.PermissionMode
	// A phase never sets or overrides the task's Execution limits: the
	// agent's (or the session's explicit) limits apply unchanged.
	// Model overrides the session's model for this phase (empty: none).
	Model string
	// Tools are the phase's turn tools, fresh for each task.
	Tools []runtime.TurnTool
}

// PhaseOutcome is how a task that carried a phase's tools ended.
type PhaseOutcome struct {
	TaskID string
	State  core.TaskState
	Error  string
	// ToolsRan counts the task's finished tool calls, from its events
	// (not the model's account), excluding read-only workflow tools.
	ToolsRan int
	// Person: the task was the person's own prompt that ran with the
	// phase's tools (between phases or while paused), not a phase task.
	Person bool
	// Failure is why the provider gave no answer (model.Failure), RetryAt when
	// it said that its limit ends.
	Failure string
	RetryAt time.Time
}

// Cancelled reports whether the task was cancelled.
func (o PhaseOutcome) Cancelled() bool { return o.State == core.TaskCancelled }

// Verdict is what the workflow decides after a phase task.
type Verdict struct {
	// Done: the workflow reached its terminal state.
	Done bool
	// Fail, when set, fails the run with this reason (resumable).
	Fail string
	// Pause, when set, pauses the run with this reason.
	Pause string
	// Detail is what the provider said, for a pause that it caused. Wait: the
	// run goes on by itself, at the time After if that is known.
	Detail string
	Wait   bool
	After  time.Time
	// Ask, when set, is a question for the person (the give-up question,
	// PRD-023); their answer goes to Instance.Decide.
	Ask *core.Question
}

// Instance is one run's workflow state. The driver calls its methods with
// the run lock held; its turn tools run on the executor's goroutine and take
// that lock themselves (Bind).
type Instance interface {
	// Bind gives the instance the run lock its tools must take and the
	// save function that persists the run (under that lock); a failed
	// save must roll the change back.
	Bind(lock sync.Locker, save func() error)
	// Decide applies the person's answer to a Verdict.Ask question.
	Decide(answer string) (Verdict, error)
	// Phase is the current state's name, e.g. "implement_goal".
	Phase() string
	// Iteration counts phase entries, Attempt the attempts at this entry.
	Iteration() int
	Attempt() int
	// Spec describes the next task for the current phase, with fresh tools.
	Spec() (PhaseSpec, error)
	// After is called when a task carrying the phase's tools ends.
	After(PhaseOutcome) (Verdict, error)
	// Snapshot is the run's context as JSON, for persistence and clients.
	Snapshot() (json.RawMessage, error)
	// Resumed tells the instance its paused or failed run starts again.
	Resumed()
}

// Interrupter is an Instance that may have a command running for a phase
// tool; a pause stops it. Called with the run lock held.
type Interrupter interface{ Interrupt() }

// Emitter is an Instance with events that no saved change implies. It calls
// emit with the run lock held.
type Emitter interface {
	BindEvents(emit func(eventType string, data map[string]any))
}

// Check is a goal's check as a client gives it (nil timeout: the default).
type Check struct {
	Command        string
	TimeoutSeconds *int
}

// StartOptions shape a new run.
type StartOptions struct {
	// SkipClarify starts goal_flow at decide_goals.
	SkipClarify bool
	// Goals starts goal_flow at implement_goal with this list.
	Goals []string
	// Checks are the person's checks of those goals, by index (PRD-064).
	Checks map[int]Check
	// Settings are per-task settings (project_dir, tools, …) for the phase
	// tasks when the session has no task of its own to copy them from.
	Settings map[string]string
	// MaxPhaseAttempts is the idle-attempt budget per phase visit (settings
	// goalFlow.maxPhaseAttempts; 0: the workflow's default).
	MaxPhaseAttempts int
	// Models picks a model per phase (settings goalFlow.models).
	Models map[string]string
	// Limits bound the goal list (settings goalFlow.limits); zero fields
	// keep the workflow's defaults.
	Limits GoalLimits
}

// GoalLimits are settings goalFlow.limits as the workflow receives them.
type GoalLimits struct {
	MaxGoals, MaxGoalText, MaxReason, MaxReceipts int
}

// Workflow creates instances.
type Workflow interface {
	Name() string
	// Start validates the intent and returns the initial instance.
	Start(intent string, opts StartOptions) (Instance, error)
	// Restore rebuilds an instance from a Snapshot.
	Restore(raw json.RawMessage) (Instance, error)
}

var (
	regMu    sync.RWMutex
	registry = map[string]Workflow{}
)

// Register adds a workflow; a second registration of a name panics.
func Register(w Workflow) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := registry[w.Name()]; dup {
		panic("workflow: duplicate registration of " + w.Name())
	}
	registry[w.Name()] = w
}

// Lookup returns a registered workflow.
func Lookup(name string) (Workflow, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	w, ok := registry[name]
	return w, ok
}

// Names lists registered workflows.
func Names() []string {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Errors the driver returns; the API maps them to HTTP statuses.
var (
	ErrUnknownWorkflow = errors.New("unknown workflow")
	ErrRunActive       = errors.New("workflow_run_active: the session already has an active workflow run")
	ErrNotFound        = errors.New("workflow run not found")
	ErrBadState        = errors.New("workflow run is not in a state that allows this")
	ErrDisabled        = errors.New("workflows are disabled")
)

//go:noinline
func badState(run *core.WorkflowRun, op string) error {
	return errs.Errorf("%w: cannot %s a %s run", ErrBadState, op, run.State)
}
