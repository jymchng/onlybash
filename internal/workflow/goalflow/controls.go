package goalflow

import (
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/workflow"
)

// Control operations (PRD-021).
const (
	OpPostpone     = "postpone"
	OpSkip         = "skip"
	OpBringForward = "bring_forward"
	OpDelete       = "delete"
)

var controlStatus = map[string]GoalStatus{OpPostpone: GoalPostponed, OpSkip: GoalSkipped, OpDelete: GoalDeleted}

// ControlResult is what a control did.
type ControlResult struct {
	Receipt *MutationReceipt
	// Requested: the control is on the active goal and waits for the safe
	// boundary; the running phase should stop.
	Requested  bool
	Idempotent bool
}

// control applies PRD-021's decision table (under the run lock). src is
// model or person.
func (f *Flow) control(op, id, reason, src string) (*ControlResult, *MutationError) {
	if f.c.State != ImplementGoal && f.c.State != VerifyGoal && src == "model" {
		return nil, reject("phase_control_unavailable_phase", "phase controls work only during implementation or verification", "Continue the current phase.")
	}
	if f.c.State == Complete {
		return nil, reject("phase_control_unavailable_phase", "the run has finished", "Start a new run.")
	}
	if _, ok := controlStatus[op]; !ok && op != OpBringForward {
		return nil, reject("operation_invalid", "unknown control "+op, "Use postpone, skip, bring_forward or delete.")
	}
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, " \t\n") {
		return nil, reject("goal_id_invalid", "goal_id must be a goal's exact id", "Copy the goal_id from the goal list.")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, reject("reason_empty", "reason is empty", "Say briefly why the plan changes.")
	}
	if n := len([]rune(reason)); n > f.lim.MaxReason {
		return nil, reject("reason_too_long", fmt.Sprintf("reason is %d characters; the limit is %d", n, f.lim.MaxReason), "Shorten the reason.")
	}
	l := &f.c.Goals
	i := l.Index(id)
	if i < 0 {
		return nil, reject("goal_id_unknown", "no goal "+id, "Copy the goal_id from the goal list (list_goals shows it).")
	}
	g := &l.Goals[i]
	idem := func() (*ControlResult, *MutationError) {
		return &ControlResult{Idempotent: true, Requested: g.ControlRequest != nil}, nil
	}
	switch {
	case g.Status.Terminal():
		if (op == OpSkip || op == OpDelete) && (g.Status == GoalSkipped || g.Status == GoalDeleted) {
			return idem()
		}
		return nil, reject("terminal", "goal "+id+" is "+string(g.Status), "Only unresolved goals can be controlled.")
	case g.Status == GoalActive:
		if g.ControlRequest != nil {
			if g.ControlRequest.Operation == op {
				return idem()
			}
			return nil, reject("already_requested", "goal "+id+" already has a "+g.ControlRequest.Operation+" request", "Stop; the run applies it when this turn ends.")
		}
		if op == OpBringForward {
			return nil, reject("active_bring_forward", "goal "+id+" is already the active goal", "Continue it.")
		}
		if op == OpPostpone && l.Unresolved() == 1 {
			return nil, reject("no_alternative", "goal "+id+" is the only unresolved goal; postponing it would change nothing", "Finish it, or skip it with a reason.")
		}
		r, merr := f.mutate(src, func(l *GoalList) (*MutationReceipt, *MutationError) {
			l.Goals[i].ControlRequest = &ControlRequest{Operation: op, Reason: reason, Source: src, At: f.clock()}
			return &MutationReceipt{Operation: op + "_requested", GoalID: id, Index: l.position(id) - 1, PreviousStatus: string(GoalActive), NewStatus: string(GoalActive), Reason: reason}, nil
		})
		if merr != nil {
			return nil, merr
		}
		return &ControlResult{Receipt: r, Requested: true}, nil
	case op == OpPostpone && g.Status == GoalPostponed:
		return idem()
	case op == OpBringForward:
		first := -1
		for j := range l.Goals {
			if j != i && l.Goals[j].Status == GoalPending {
				first = j
				break
			}
		}
		if g.Status == GoalPending && (first < 0 || first > i) {
			return idem() // already first among pending
		}
		prev := g.Status
		r, merr := f.mutate(src, func(l *GoalList) (*MutationReceipt, *MutationError) {
			moved := l.Goals[i]
			moved.Status, moved.Reason = GoalPending, reason
			l.Goals = append(l.Goals[:i], l.Goals[i+1:]...)
			at := len(l.Goals)
			for j := range l.Goals {
				if l.Goals[j].Status == GoalPending {
					at = j
					break
				}
			}
			l.Goals = append(l.Goals, Goal{})
			copy(l.Goals[at+1:], l.Goals[at:])
			l.Goals[at] = moved
			return &MutationReceipt{Operation: op, GoalID: id, Index: l.position(id) - 1, PreviousStatus: string(prev), NewStatus: string(GoalPending), Reason: reason}, nil
		})
		if merr != nil {
			return nil, merr
		}
		return &ControlResult{Receipt: r}, nil
	default: // pending or postponed: postpone, skip, delete at once
		prev := g.Status
		next := controlStatus[op]
		r, merr := f.mutate(src, func(l *GoalList) (*MutationReceipt, *MutationError) {
			l.Goals[i].Status, l.Goals[i].Reason = next, reason
			return &MutationReceipt{Operation: op, GoalID: id, Index: l.position(id) - 1, PreviousStatus: string(prev), NewStatus: string(next), Reason: reason}, nil
		})
		if merr != nil {
			return nil, merr
		}
		return &ControlResult{Receipt: r}, nil
	}
}

// finalizeActiveControl applies a pending request on the active goal
// (021 §3): status set, next goal scheduled or summarize, one receipt,
// saved. Keyed on the request's presence, so it runs exactly once.
func (f *Flow) finalizeActiveControl() (workflow.Verdict, error) {
	act := f.c.Goals.Active()
	if act == nil || act.ControlRequest == nil {
		return workflow.Verdict{}, nil
	}
	req := *act.ControlRequest
	id := act.ID
	snap := f.c.clone()
	f.batching = true
	_, merr := f.mutate(req.Source, func(l *GoalList) (*MutationReceipt, *MutationError) {
		g := &l.Goals[l.Index(id)]
		g.ControlRequest = nil
		g.Status, g.Reason = controlStatus[req.Operation], req.Reason
		l.activateNext()
		return &MutationReceipt{Operation: req.Operation, GoalID: id, Index: l.position(id) - 1, PreviousStatus: string(GoalActive), NewStatus: string(controlStatus[req.Operation]), Reason: req.Reason}, nil
	})
	if merr != nil {
		f.batching = false
		f.c = snap
		return workflow.Verdict{}, merr
	}
	next := ImplementGoal
	if f.c.Goals.ActiveID == "" {
		next = Summarize
	}
	f.enter(next)
	f.batching = false
	if err := f.saved(); err != nil {
		f.c = snap
		return workflow.Verdict{}, err
	}
	return workflow.Verdict{}, nil
}

// Control is the person's control of a goal (020 §3, 021 §5), with an
// optional If-Match revision. Requested reports a request on the active
// goal: the driver cancels the running phase task, and After finalises.
func (f *Flow) Control(op, id, reason string, ifMatch *int64) (*ControlResult, error) {
	if err := f.checkRevision(ifMatch); err != nil {
		return nil, err
	}
	r, merr := f.control(op, id, reason, "person")
	if merr != nil {
		return nil, merr
	}
	return r, nil
}
