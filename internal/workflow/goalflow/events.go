package goalflow

import (
	"encoding/json"
	"strings"
)

// Event is one goal.* or workflow.* event a saved change implies (PRD-024
// §2). The server appends it to the run's event stream after the save.
type Event struct {
	Type string
	Data map[string]any
}

// EventTextLimit bounds texts in event payloads, the final summary excepted;
// GET returns them whole.
const EventTextLimit = 512

// listedGoals is how many goals goal.list_initialized carries.
const listedGoals = 50

//go:noinline
func bound(s string) string {
	if len(s) <= EventTextLimit {
		return s
	}
	cut := EventTextLimit
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// Decode reads a run's stored context.
func Decode(raw json.RawMessage) (*Context, error) {
	var c Context
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Diff is the events between two saved contexts of one run, in the order
// they happened: goal-list receipts first, then the phase change, then a
// retry. prev nil is the run's first save.
func Diff(prev *Context, next *Context) []Event {
	if next == nil {
		return nil
	}
	base := &Context{State: Clarify}
	if prev != nil {
		base = prev
	}
	out := checkEvents(base, next)
	verified, controlled := false, ""
	for _, r := range next.Goals.Receipts {
		if r.Revision <= base.Goals.Revision {
			continue
		}
		data := map[string]any{"revision": r.Revision, "operation": r.Operation, "goal_id": r.GoalID, "source": r.Source}
		switch op := r.Operation; {
		case op == "finalize":
			goals := make([]map[string]any, 0, min(len(next.Goals.Goals), listedGoals))
			for i, g := range next.Goals.Goals {
				if i == listedGoals {
					break
				}
				goals = append(goals, map[string]any{"goal_id": g.ID, "text": bound(g.Text)})
			}
			out = append(out, Event{"goal.list_initialized", map[string]any{"revision": r.Revision, "goal_count": next.Goals.Live(), "goals": goals, "source": r.Source}})
		case op == "append" || op == "insert" || op == "edit" || op == "move" || op == "check_set" || op == "check_cleared":
			data["index"] = r.Index
			data["goal_count"] = next.Goals.Live()
			data["active_goal_id"] = r.ActiveGoalID
			if r.ActiveGoalID != "" {
				data["active_goal_index"] = next.Goals.position(r.ActiveGoalID) - 1
			}
			if g := goalByID(next, r.GoalID); g != nil {
				data["text"] = bound(g.Text)
				if op == "check_set" && g.Check != nil {
					data["check"] = bound(g.Check.Command)
				}
			}
			out = append(out, Event{"goal.list_mutated", data})
		case strings.HasSuffix(op, "_requested"):
			data["operation"] = strings.TrimSuffix(op, "_requested")
			data["reason"] = bound(r.Reason)
			data["phase"] = r.Phase
			data["index"] = r.Index
			out = append(out, Event{"goal.control_requested", data})
		case op == OpPostpone || op == OpSkip || op == OpDelete || op == OpBringForward:
			data["previous_status"] = r.PreviousStatus
			data["status"] = r.NewStatus
			data["reason"] = bound(r.Reason)
			data["index"] = r.Index
			data["goal_count"] = next.Goals.Live()
			data["disposition"] = "applied"
			if r.HadPersonCheck {
				data["had_person_check"] = true
			}
			if r.PreviousStatus == string(GoalActive) {
				data["disposition"] = "finalized"
				controlled = op
			}
			out = append(out, Event{"goal.plan_mutated", data})
		case op == "verify":
			verified = true
			g := goalByID(next, r.GoalID)
			data = map[string]any{"revision": r.Revision, "goal_id": r.GoalID, "index": r.Index, "goal_count": next.Goals.Live()}
			if g != nil {
				data["attempts"], data["evidence"], data["text"] = g.Attempts, bound(g.VerificationEvidence), bound(g.Text)
			}
			out = append(out, Event{"goal.verified", data})
		}
	}
	if prev != nil && (next.State != prev.State || next.PhaseIteration != prev.PhaseIteration) {
		data := map[string]any{"from": string(prev.State), "to": string(next.State)}
		if controlled != "" {
			data["control"] = controlled
		} else if p, ok := phases[prev.State]; ok {
			data["tool"] = p.tool
		}
		if g := prev.Goals.Active(); g != nil {
			data["goal_id"] = g.ID
			data["goal_index"] = prev.Goals.position(g.ID) - 1
		}
		switch {
		case prev.State == ImplementGoal && next.State == VerifyGoal:
			if g := goalByID(next, next.Goals.ActiveID); g != nil {
				data["summary"], data["files"] = bound(g.ImplementationSummary), g.Files
			}
		case prev.State == VerifyGoal:
			data["satisfied"] = verified
			if !verified {
				if g := goalByID(next, next.Goals.ActiveID); g != nil {
					data["evidence"], data["attempt"] = bound(g.VerificationEvidence), g.Attempts+1
				}
			}
		}
		if next.State != prev.State || controlled == "" {
			out = append(out, Event{"workflow.transition", data})
		}
	}
	if prev != nil && next.State == prev.State && next.PhaseIteration == prev.PhaseIteration {
		pa, na := prev.Attempts, next.Attempts
		if na.Idle+na.Working > pa.Idle+pa.Working {
			kind, count, limit := "idle", na.Idle, na.IdleLimit
			if na.LastWorked {
				kind, count, limit = "working", na.Working, 3*max(na.IdleLimit, 1)
			}
			if limit == 0 {
				limit = MaxAttempts
			}
			if count >= limit {
				return out // the budget ran out: workflow.gave_up follows
			}
			out = append(out, Event{"workflow.phase_retry", map[string]any{
				"phase": string(next.State), "kind": kind, "count": count + 1, "limit": limit,
				"expected_tool": phases[next.State].tool, "error": bound(na.LastError),
			}})
		}
	}
	return out
}

// PhaseInfo is the goal-flow part of a workflow.phase event.
func PhaseInfo(c *Context) map[string]any {
	limit := c.Attempts.IdleLimit
	if limit <= 0 {
		limit = MaxAttempts
	}
	d := map[string]any{"attempt_limit": limit, "goal_count": c.Goals.Live(), "revision": c.Goals.Revision}
	if c.Attempts.LastWorked {
		d["attempt_limit"] = 3 * limit
	}
	if g := c.Goals.Active(); g != nil && (c.State == ImplementGoal || c.State == VerifyGoal) {
		d["goal_id"], d["goal_index"], d["goal_text"] = g.ID, c.Goals.position(g.ID)-1, bound(g.Text)
	}
	return d
}

// Outcome is the goal-flow part of workflow.completed and workflow.failed.
// The summary is the run's answer to the person, so it is whole (at most
// Limits.MaxSummary).
func Outcome(c *Context) map[string]any {
	n := c.Goals.Counts()
	return map[string]any{
		"summary": c.Summary, "files_affected": c.FilesAffected, "fail_reason": bound(c.FailReason),
		"goals": map[string]int{"verified": n[GoalVerified], "skipped": n[GoalSkipped], "deleted": n[GoalDeleted],
			"pending": n[GoalPending] + n[GoalActive] + n[GoalPostponed]},
	}
}

//go:noinline
func goalByID(c *Context, id string) *Goal {
	if i := c.Goals.Index(id); i >= 0 {
		return &c.Goals.Goals[i]
	}
	return nil
}
