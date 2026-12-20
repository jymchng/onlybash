package goalflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// guard binds a task's tools to the phase it was built for: a transition
// recorded once per task, and never for another phase (019 §3).
type guard struct {
	phase State
	done  bool
}

// tools are state s's turn tools (f.mu held).
func (f *Flow) tools(s State) []runtime.TurnTool {
	g := &guard{phase: s}
	var out []runtime.TurnTool
	switch s {
	case Clarify:
		out = append(out, f.completeClarification(g))
	case DecideGoals:
		out = append(out, f.finalizeGoals(g))
	case ImplementGoal:
		out = append(out, f.goalImplemented(g))
		out = append(out, f.mutationTools(g)...)
		out = append(out, f.controlTools(g)...)
	case VerifyGoal:
		out = append(out, f.verifyGoal(g))
		out = append(out, f.mutationTools(g)...)
		out = append(out, f.controlTools(g)...)
	case Summarize:
		out = append(out, f.completeWorkflow(g))
	}
	return out
}

func obj(props map[string]any, required ...string) map[string]any {
	if required == nil {
		// Never "required": null: providers refuse it (found in the live
		// run: "null is not of type array").
		required = []string{}
	}
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func strList(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

func fail(e *MutationError) (map[string]any, bool) {
	return map[string]any{"ok": false, "error": e.Msg, "error_code": e.Code, "fix": e.Fix}, true
}

// decode decodes strictly: unknown fields are refused, as the schema says.
func decode(raw json.RawMessage, v any) *MutationError {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return reject("arguments_invalid", "arguments do not match the schema: "+err.Error(), "Call the tool again with exactly the documented parameters.")
	}
	return nil
}

// transition wraps a transition tool's body with the shared rules.
func (f *Flow) transition(g *guard, name, desc string, params map[string]any, body func(raw json.RawMessage) (map[string]any, *MutationError)) runtime.TurnTool {
	return runtime.TurnTool{
		Schema:   model.ToolSchema{Name: name, Description: desc, Parameters: params},
		EndsTurn: true,
		Pinned:   true,
		Call: func(_ context.Context, raw json.RawMessage) (map[string]any, bool) {
			f.lk.Lock()
			defer f.lk.Unlock()
			if g.done || f.recorded != nil {
				return fail(reject("transition_already_recorded", "this phase's transition is already recorded", "Stop; the next phase starts on its own."))
			}
			if f.c.State != g.phase {
				return fail(reject("phase_changed", fmt.Sprintf("%s belongs to the %s phase; the run is in %s", name, g.phase, f.c.State), "Use the current phase's tool."))
			}
			if a := f.c.Goals.Active(); a != nil && a.ControlRequest != nil {
				return fail(reject("control_requested", "a "+a.ControlRequest.Operation+" of the current goal is pending", "Stop; the run applies it when this turn ends."))
			}
			// The tool's data and the next phase are saved together: the
			// durable boundary (022 §4). A failed save rolls both back.
			snap := f.c.clone()
			f.batching = true
			data, merr := body(raw)
			f.batching = false
			if merr == nil {
				if err := f.saved(); err != nil {
					merr = storeErr(err)
				}
			}
			if merr != nil {
				f.c, f.recorded = snap, nil
				return fail(merr)
			}
			g.done = true
			data["ok"] = true
			return data, false
		},
	}
}

func (f *Flow) completeClarification(g *guard) runtime.TurnTool {
	return f.transition(g, "complete_clarification",
		"End the clarify phase: record the questions asked and the answers received (or that none were needed). The goal-decision phase starts next.",
		obj(map[string]any{"notes": str("Summary of the questions asked and the answers received; may say no questions were needed.")}, "notes"),
		func(raw json.RawMessage) (map[string]any, *MutationError) {
			var a struct {
				Notes string `json:"notes"`
			}
			if e := decode(raw, &a); e != nil {
				return nil, e
			}
			if strings.TrimSpace(a.Notes) == "" {
				return nil, reject("notes_empty", "notes are empty", "Summarize the questions and answers, or say no questions were needed.")
			}
			if n := len([]rune(a.Notes)); n > f.lim.MaxSummary {
				return nil, reject("notes_too_long", fmt.Sprintf("notes are %d characters; the limit is %d", n, f.lim.MaxSummary), "Shorten the notes.")
			}
			f.c.ClarificationNotes = strings.TrimSpace(a.Notes)
			f.recorded = &recorded{tool: "complete_clarification"}
			if e := f.advance(DecideGoals); e != nil {
				return nil, e
			}
			return map[string]any{"message": "Clarification recorded. The goal-decision phase starts next."}, nil
		})
}

func (f *Flow) finalizeGoals(g *guard) runtime.TurnTool {
	item := map[string]any{"anyOf": []any{
		map[string]any{"type": "string"},
		map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []string{"text"}},
	}}
	return f.transition(g, "finalize_goals",
		"End the goal-decision phase with the ordered list of concrete, testable goals. Implementation starts with goal 1.",
		obj(map[string]any{"goals": map[string]any{"type": "array", "items": item, "minItems": 1, "description": "Ordered goals, each a string."}}, "goals"),
		func(raw json.RawMessage) (map[string]any, *MutationError) {
			var a struct {
				Goals json.RawMessage `json:"goals"`
			}
			if e := decode(raw, &a); e != nil {
				return nil, e
			}
			var items []any
			if err := json.Unmarshal(a.Goals, &items); err != nil || a.Goals == nil {
				return nil, reject("goals_not_array", "goals must be an array", "Pass goals as an array of strings.")
			}
			if e := f.initGoals(items, string(DecideGoals)); e != nil {
				return nil, e
			}
			f.recorded = &recorded{tool: "finalize_goals"}
			if e := f.advance(ImplementGoal); e != nil {
				return nil, e
			}
			n := len(f.c.Goals.Goals)
			return map[string]any{"goal_count": n, "revision": f.c.Goals.Revision,
				"message": fmt.Sprintf("%d goals recorded. Implementation starts with goal 1.", n)}, nil
		})
}

// checkWork validates summary and files shared by goal_implemented and
// complete_workflow.
func (f *Flow) checkWork(summary string, files []string) (string, []string, *MutationError) {
	s := strings.TrimSpace(summary)
	if s == "" {
		return "", nil, reject("summary_empty", "summary is empty", "Say what was done.")
	}
	if n := len([]rune(s)); n > f.lim.MaxSummary {
		return "", nil, reject("summary_too_long", fmt.Sprintf("summary is %d characters; the limit is %d", n, f.lim.MaxSummary), "Shorten the summary.")
	}
	var out []string
	for _, p := range files {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if len([]rune(p)) > f.lim.MaxFilePath {
			return "", nil, reject("files_invalid", fmt.Sprintf("a path is longer than %d characters", f.lim.MaxFilePath), "Pass file paths, one per item.")
		}
		out = append(out, p)
	}
	if len(out) > f.lim.MaxFiles {
		return "", nil, reject("files_invalid", fmt.Sprintf("%d files exceed the limit of %d", len(out), f.lim.MaxFiles), "List the most important files only.")
	}
	return s, out, nil
}

func (f *Flow) goalImplemented(g *guard) runtime.TurnTool {
	return f.transition(g, "goal_implemented",
		"End the implement phase for the current goal: what was done and the files changed. Verification starts next.",
		obj(map[string]any{"summary": str("What was done for the current goal."), "files": strList("Files created or changed.")}, "summary", "files"),
		func(raw json.RawMessage) (map[string]any, *MutationError) {
			var a struct {
				Summary string   `json:"summary"`
				Files   []string `json:"files"`
			}
			if e := decode(raw, &a); e != nil {
				return nil, reject("files_invalid", e.Msg, "Pass summary as a string and files as an array of strings.")
			}
			s, files, e := f.checkWork(a.Summary, a.Files)
			if e != nil {
				return nil, e
			}
			act := f.c.Goals.Active()
			if act == nil {
				return nil, reject("no_active_goal", "there is no active goal", "Stop; the run moves on by itself.")
			}
			act.Attempts++
			act.ImplementationSummary, act.Files = s, files
			f.c.FilesAffected = mergeFiles(f.c.FilesAffected, files)
			f.recorded = &recorded{tool: "goal_implemented"}
			if e := f.advance(VerifyGoal); e != nil {
				return nil, e
			}
			return map[string]any{"goal_id": act.ID, "attempts": act.Attempts, "message": "Implementation recorded. Verification starts next."}, nil
		})
}

func (f *Flow) verifyGoal(g *guard) runtime.TurnTool {
	return f.transition(g, "verify_goal",
		"End the verify phase with the verdict for the current goal and the concrete evidence for it. satisfied=false sends the goal back to implementation.",
		obj(map[string]any{"satisfied": map[string]any{"type": "boolean", "description": "Whether the goal is satisfied."}, "evidence": str("What was checked and what it showed.")}, "satisfied", "evidence"),
		func(raw json.RawMessage) (map[string]any, *MutationError) {
			var a struct {
				Satisfied *bool  `json:"satisfied"`
				Evidence  string `json:"evidence"`
			}
			if e := decode(raw, &a); e != nil {
				return nil, e
			}
			if a.Satisfied == nil {
				return nil, reject("satisfied_missing", "satisfied is required", "Pass satisfied as true or false.")
			}
			ev := strings.TrimSpace(a.Evidence)
			if ev == "" {
				return nil, reject("evidence_empty", "evidence is empty", "Say what you checked and what it showed.")
			}
			if n := len([]rune(ev)); n > f.lim.MaxSummary {
				return nil, reject("evidence_too_long", fmt.Sprintf("evidence is %d characters; the limit is %d", n, f.lim.MaxSummary), "Shorten the evidence.")
			}
			act := f.c.Goals.Active()
			if act == nil {
				return nil, reject("no_active_goal", "there is no active goal", "Stop; the run moves on by itself.")
			}
			id := act.ID
			if !*a.Satisfied {
				act.VerificationEvidence = ev
				f.recorded = &recorded{tool: "verify_goal"}
				if e := f.advance(ImplementGoal); e != nil {
					return nil, e
				}
				return map[string]any{"goal_id": id, "satisfied": false, "message": "Verdict recorded. The goal goes back to implementation."}, nil
			}
			_, e := f.mutate("model", func(l *GoalList) (*MutationReceipt, *MutationError) {
				gl := &l.Goals[l.Index(id)]
				gl.VerificationEvidence, gl.Status = ev, GoalVerified
				l.activateNext()
				return &MutationReceipt{Operation: "verify", GoalID: id, Index: l.position(id) - 1, PreviousStatus: string(GoalActive), NewStatus: string(GoalVerified)}, nil
			})
			if e != nil {
				return nil, e
			}
			f.recorded = &recorded{tool: "verify_goal", satisfied: true}
			next := ImplementGoal
			if f.c.Goals.ActiveID == "" {
				next = Summarize
			}
			if e := f.advance(next); e != nil {
				return nil, e
			}
			return map[string]any{"goal_id": id, "satisfied": true, "next_goal_id": f.c.Goals.ActiveID, "message": "Verdict recorded."}, nil
		})
}

func (f *Flow) completeWorkflow(g *guard) runtime.TurnTool {
	return f.transition(g, "complete_workflow",
		"End the run with the final summary (verified, skipped and deleted goals) and every file affected.",
		obj(map[string]any{"summary": str("The final summary."), "files": strList("Every file affected.")}, "summary", "files"),
		func(raw json.RawMessage) (map[string]any, *MutationError) {
			var a struct {
				Summary string   `json:"summary"`
				Files   []string `json:"files"`
			}
			if e := decode(raw, &a); e != nil {
				return nil, reject("files_invalid", e.Msg, "Pass summary as a string and files as an array of strings.")
			}
			if n := f.c.Goals.Unresolved(); n > 0 {
				return nil, reject("pending_goals", fmt.Sprintf("%d goals are unresolved", n), "Only an unresolved-free list can be summarized; the run returns to them by itself.")
			}
			s, files, e := f.checkWork(a.Summary, a.Files)
			if e != nil {
				return nil, e
			}
			f.c.Summary, f.c.FilesAffected = s, mergeFiles(f.c.FilesAffected, files)
			f.recorded = &recorded{tool: "complete_workflow"}
			if e := f.advance(Complete); e != nil {
				return nil, e
			}
			return map[string]any{"message": "Workflow complete."}, nil
		})
}

// mutationTools are append_goal, insert_goal and list_goals (020 §2): they
// never end the turn.
func (f *Flow) mutationTools(g *guard) []runtime.TurnTool {
	result := func(r *MutationReceipt) map[string]any {
		l := &f.c.Goals
		return map[string]any{"ok": true, "operation": r.Operation, "goal_id": r.GoalID, "index": r.Index,
			"goal_count": l.Live(), "revision": l.Revision, "active_goal_id": l.ActiveID,
			"active_goal_index": l.position(l.ActiveID) - 1,
			"message":           "Goal added and saved. Continue the current goal; the new goal is pending."}
	}
	phaseOK := func() *MutationError {
		if f.c.State != ImplementGoal && f.c.State != VerifyGoal || f.c.State != g.phase {
			return reject("goal_mutation_unavailable_phase", "goals can be added only during implementation or verification", "Continue the current phase.")
		}
		return nil
	}
	return []runtime.TurnTool{
		{
			Schema: model.ToolSchema{Name: "append_goal", Description: "Add a necessary goal the list lacks, at the end. Does not change the phase: continue the current goal.",
				Parameters: obj(map[string]any{"goal": str("The new goal: concrete and testable.")}, "goal")},
			Call: func(_ context.Context, raw json.RawMessage) (map[string]any, bool) {
				f.lk.Lock()
				defer f.lk.Unlock()
				var a struct {
					Goal *string `json:"goal"`
				}
				if e := decode(raw, &a); e != nil {
					return fail(reject("goal_text_invalid", e.Msg, "Pass goal as a string."))
				}
				if e := phaseOK(); e != nil {
					return fail(e)
				}
				if a.Goal == nil {
					return fail(reject("goal_text_invalid", "goal is required", "Pass goal as a string."))
				}
				r, e := f.insert(*a.Goal, nil, string(g.phase), "model")
				if e != nil {
					return fail(e)
				}
				return result(r), false
			},
		},
		{
			Schema: model.ToolSchema{Name: "insert_goal", Description: "Add a necessary goal the list lacks at a zero-based position. Does not change the phase: continue the current goal.",
				Parameters: obj(map[string]any{"index": map[string]any{"type": "integer", "minimum": 0, "description": "Zero-based position; the list length appends."}, "goal": str("The new goal: concrete and testable.")}, "index", "goal")},
			Call: func(_ context.Context, raw json.RawMessage) (map[string]any, bool) {
				f.lk.Lock()
				defer f.lk.Unlock()
				var a struct {
					Index *int    `json:"index"`
					Goal  *string `json:"goal"`
				}
				if e := decode(raw, &a); e != nil {
					return fail(reject("goal_index_invalid", e.Msg, "Pass index as an integer and goal as a string."))
				}
				if e := phaseOK(); e != nil {
					return fail(e)
				}
				if a.Goal == nil {
					return fail(reject("goal_text_invalid", "goal is required", "Pass goal as a string."))
				}
				if a.Index == nil {
					return fail(reject("goal_index_invalid", "index is required", "Pass a zero-based index."))
				}
				r, e := f.insert(*a.Goal, a.Index, string(g.phase), "model")
				if e != nil {
					return fail(e)
				}
				return result(r), false
			},
		},
		{
			Schema: model.ToolSchema{Name: "list_goals", Description: "Show the ordered goal list with ids, statuses, attempts and the revision.",
				Parameters: obj(map[string]any{"all": map[string]any{"type": "boolean", "description": "The whole list rather than a window around the current goal."}})},
			Call: func(_ context.Context, raw json.RawMessage) (map[string]any, bool) {
				f.lk.Lock()
				defer f.lk.Unlock()
				var a struct {
					All bool `json:"all"`
				}
				if e := decode(raw, &a); e != nil {
					return fail(e)
				}
				l := &f.c.Goals
				return map[string]any{"ok": true, "revision": l.Revision, "active_goal_id": l.ActiveID, "list": l.Render(a.All)}, false
			},
		},
	}
}

func mergeFiles(have, add []string) []string {
	seen := map[string]bool{}
	for _, p := range have {
		seen[p] = true
	}
	for _, p := range add {
		if !seen[p] {
			have = append(have, p)
			seen[p] = true
		}
	}
	return have
}

// advance validates and enters the next state.
func (f *Flow) advance(next State) *MutationError {
	if _, err := f.c.State.TransitionTo(next); err != nil {
		return reject("transition_invalid", err.Error(), "Report this; the phase did not change.")
	}
	f.enter(next)
	return nil
}

// controlTools are postpone_goal, skip_goal, bring_forward_goal and
// delete_goal (021 §1). A control of the active goal ends the turn.
func (f *Flow) controlTools(g *guard) []runtime.TurnTool {
	desc := map[string]string{
		OpPostpone:     "Defer a goal until the other eligible goals have run. On the current goal it is applied when this turn ends: start no new work after it.",
		OpSkip:         "Mark a goal not done (never claimed verified). On the current goal it is applied when this turn ends: start no new work after it.",
		OpBringForward: "Move a pending or postponed goal before the first other pending goal. Not for the current goal.",
		OpDelete:       "Remove a goal from the plan (its history is kept). On the current goal it is applied when this turn ends: start no new work after it.",
	}
	var out []runtime.TurnTool
	for _, op := range []string{OpPostpone, OpSkip, OpBringForward, OpDelete} {
		op := op
		out = append(out, runtime.TurnTool{
			Schema: model.ToolSchema{Name: op + "_goal", Description: desc[op],
				Parameters: obj(map[string]any{"goal_id": str("The goal's exact goal_id from the list."), "reason": str("Why the plan changes, briefly.")}, "goal_id", "reason")},
			EndsTurnIf: func(d map[string]any) bool { return d["control_requested"] == true },
			Call: func(_ context.Context, raw json.RawMessage) (map[string]any, bool) {
				f.lk.Lock()
				defer f.lk.Unlock()
				var a struct {
					GoalID string `json:"goal_id"`
					Reason string `json:"reason"`
				}
				if e := decode(raw, &a); e != nil {
					return fail(reject("goal_id_invalid", e.Msg, "Pass goal_id and reason as strings; no index."))
				}
				if f.recorded != nil || g.done {
					return fail(reject("transition_already_recorded", "this phase's transition is already recorded", "Stop; the next phase starts on its own."))
				}
				if f.c.State != g.phase {
					return fail(reject("phase_control_unavailable_phase", "this control belongs to an earlier phase", "Use the current phase's tools."))
				}
				res, merr := f.control(op, a.GoalID, a.Reason, "model")
				if merr != nil {
					return fail(merr)
				}
				l := &f.c.Goals
				data := map[string]any{"ok": true, "operation": op, "goal_id": a.GoalID, "revision": l.Revision,
					"active_goal_id": l.ActiveID, "idempotent": res.Idempotent}
				if res.Requested {
					data["control_requested"] = true
					data["disposition"] = "control_requested"
					data["message"] = "Saved. Start no new work; the goal-flow applies it when this turn ends."
				} else {
					data["disposition"] = "applied"
					data["message"] = "Saved. The plan changed; continue the current goal."
				}
				return data, false
			},
		})
	}
	return out
}
