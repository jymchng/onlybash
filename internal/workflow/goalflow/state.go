// Package goalflow is the goal_flow workflow (PRDs 019–021): clarify the
// intent, decide an ordered goal list, implement and verify each goal, then
// summarize. A phase changes only when its transition tool succeeds; the
// assistant's text is never parsed.
package goalflow

import (
	"errors"

	"github.com/jymchng/onlybash/internal/errs"
)

// State is a goal-flow phase.
type State string

const (
	Clarify       State = "clarify"
	DecideGoals   State = "decide_goals"
	ImplementGoal State = "implement_goal"
	VerifyGoal    State = "verify_goal"
	Summarize     State = "summarize"
	Complete      State = "complete" // terminal
	Failed        State = "failed"   // terminal for the state machine; the run is resumable
)

// ErrIllegalEdge is returned for a transition the DAG does not allow.
var ErrIllegalEdge = errors.New("goal_flow: illegal transition")

var edges = map[State][]State{
	Clarify:       {DecideGoals, Failed, Clarify},
	DecideGoals:   {ImplementGoal, Failed, DecideGoals},
	ImplementGoal: {VerifyGoal, ImplementGoal, Summarize, Failed},
	VerifyGoal:    {ImplementGoal, Summarize, Failed, VerifyGoal},
	Summarize:     {Complete, Failed, Summarize},
	// A failed run resumes at the phase it failed in (kept in the context).
	Failed: {Clarify, DecideGoals, ImplementGoal, VerifyGoal, Summarize},
}

// Valid reports whether s is a known state.
func (s State) Valid() bool {
	_, ok := edges[s]
	return ok || s == Complete
}

// Terminal reports whether no phase runs in s.
func (s State) Terminal() bool { return s == Complete || s == Failed }

// TransitionTo validates s → next: the single source of truth for the DAG.
func (s State) TransitionTo(next State) (State, error) {
	if !next.Valid() {
		return s, errs.Errorf("%w: unknown state %q", ErrIllegalEdge, next)
	}
	for _, to := range edges[s] {
		if to == next {
			return next, nil
		}
	}
	return s, errs.Errorf("%w: %s -> %s", ErrIllegalEdge, s, next)
}

// phaseInfo is a phase's fixed specification (019 §2). A phase imposes no
// turn cap of its own: it uses the agent's configured limit (0 = unlimited).
type phaseInfo struct {
	plan bool   // narrowed to plan mode unless changed during the active workflow
	tool string // the transition tool
	call string // how prompts name the call
}

var phases = map[State]phaseInfo{
	Clarify:       {plan: true, tool: "complete_clarification", call: "complete_clarification(notes)"},
	DecideGoals:   {plan: true, tool: "finalize_goals", call: "finalize_goals(goals)"},
	ImplementGoal: {tool: "goal_implemented", call: "goal_implemented(summary, files)"},
	VerifyGoal:    {tool: "verify_goal", call: "verify_goal(satisfied, evidence)"},
	Summarize:     {plan: true, tool: "complete_workflow", call: "complete_workflow(summary, files)"},
}
