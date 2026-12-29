package runtime

// enter_plan_mode and exit_plan_mode, Claude Code's EnterPlanMode and
// ExitPlanMode: in plan mode the agent
// researches without changing anything, then presents its plan here. The
// user approves it (choosing whether edits are then auto-accepted or
// approved one by one) or sends the agent back to planning.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

const (
	planAcceptEdits = "Yes, and auto-accept edits"
	planManual      = "Yes, and manually approve edits"
	planKeep        = "No, keep planning"
	planAuto        = "Yes, and use auto mode"
	planBypass      = "Yes, and go back to bypassing permissions"
)

// enterPlanModeTool is Claude Code's EnterPlanMode. It only takes something
// away, so nobody is asked; leaving plan mode is the person's decision.
func (e *EngineImpl) enterPlanModeTool(cfg *Config) tool {
	return tool{
		schema: model.ToolSchema{
			Name: "enter_plan_mode",
			Description: "Turn plan mode on before you start a task whose approach the user should agree to first: several reasonable ways, a change of structure, or many files. In plan mode you only read and research; exit_plan_mode then presents your plan for approval.\n" +
				"- Not for small or clear changes, for research, or when the user told you to go ahead.",
			Parameters: objectSchema(map[string]any{}),
		},
		exec: func(context.Context, json.RawMessage) toolResult {
			if isSubagent(cfg) {
				return errorResult("only the main agent can turn plan mode on; carry on with your task")
			}
			if plansBeside(cfg) {
				return toolResult{Data: map[string]any{"mode": string(permissionMode(cfg)), "message": planBesideOn}}
			}
			was := effectiveMode(cfg)
			if was == core.PermPlan {
				return errorResult("plan mode is already on")
			}
			if cfg.Session != nil { // first: a person may change the mode at once
				cfg.Modes.planned(cfg.Session.ID, was)
			}
			e.setPermissionMode(cfg, core.PermPlan)
			return toolResult{Data: map[string]any{"mode": string(core.PermPlan), "message": "Plan mode is on: nothing that changes files or state will run; tests and builds may, when they are allowed. Read and research, ask the user what is unclear, then present the plan with exit_plan_mode."}}
		},
	}
}

// approvedMode is the mode that the first answer to a plan leads to: file
// edits without questions, or the mode the model came from when that asks
// less.
func approvedMode(cfg *Config) (label, does string, mode core.PermissionMode) {
	if cfg.Session != nil {
		switch was := cfg.Modes.wasBeforePlan(cfg.Session.ID); {
		case was == core.PermAuto && !cfg.NoAuto:
			return planAuto, "Leave plan mode; auto mode goes on as before", was
		case was == core.PermBypass && !cfg.NoBypass:
			return planBypass, "Leave plan mode; nothing asks, as before", was
		}
	}
	return planAcceptEdits, "Leave plan mode; file edits run without asking", core.PermAcceptEdits
}

type exitPlanArgs struct {
	Plan string `json:"plan"`
}

func (e *EngineImpl) exitPlanModeTool(cfg *Config) tool {
	return tool{
		schema: model.ToolSchema{
			Name: "exit_plan_mode",
			Description: "Present your plan to the user and ask to leave plan mode. Use it only in plan mode or after you were told that the user wants a plan, when the plan for a task that changes code is ready; not for research-only tasks, where you simply answer.\n" +
				"- The plan should be concise and concrete: what you will change, in which files, and how you will check it.\n" +
				"- If the user approves, carry out the plan; plan mode ends with that. If not, keep researching and refine the plan; ask the user if something is unclear.",
			Parameters: objectSchema(map[string]any{
				"plan": stringSchema("The plan, in markdown."),
			}, "plan"),
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args exitPlanArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			if strings.TrimSpace(args.Plan) == "" {
				return errorResult("plan is required")
			}
			beside := plansBeside(cfg)
			if permissionMode(cfg) != core.PermPlan && !beside {
				return errorResult("plan mode is not on; carry on with the task")
			}
			yes, does, next := approvedMode(cfg)
			q := core.Question{
				Kind:     core.QuestionPlan,
				Header:   "Plan",
				Question: "Here is OnlyBash's plan:\n\n" + strings.TrimSpace(args.Plan) + "\n\nWould you like to proceed?",
				Options: []core.QuestionOption{
					{Label: yes, Description: does},
					{Label: planManual, Description: "Leave plan mode; each edit asks first", Scope: core.ScopeOnce},
					{Label: planKeep, Description: "Stay in plan mode", Scope: core.ScopeNo},
				},
			}
			if beside {
				q.Options = besideOptions(cfg)
			}
			answers, err := cfg.Ask(ctx, []core.Question{q})
			if err != nil {
				if errors.Is(err, ErrDeclined) {
					r := errorResult("The user did not approve the plan. Do not carry it out; wait for the user to say what to change.")
					r.stop = true
					return r
				}
				return errorResult("%v", err)
			}
			edited := changedPlan(answers[core.PlanAnswer], args.Plan)
			comments := answers[core.PlanCommentsAnswer]
			noted := ""
			if comments != "" {
				noted = planNotes + comments + "\n"
			}
			if beside {
				if r := e.approvedBeside(cfg, answers[q.Question], noted, edited, answers[core.PlanClearAnswer] != ""); r != nil {
					return *r
				}
			}
			switch a := answers[q.Question]; a {
			case yes:
				e.setPermissionMode(cfg, next)
				if answers[core.PlanClearAnswer] != "" {
					return toolResult{stop: true, hookStop: planMoved, Data: map[string]any{"approved": true, "mode": string(next), "message": planMoved + noted + edited}}
				}
				told := "Plan mode is off and file edits are accepted automatically."
				if next != core.PermAcceptEdits {
					told = "Plan mode is off; the permission mode is again the one from before."
				}
				return toolResult{Data: map[string]any{"approved": true, "mode": string(next), "message": "The user approved your plan. " + told + noted + edited + carryOutPlan}}
			case planManual:
				e.setPermissionMode(cfg, core.PermManual)
				return toolResult{Data: map[string]any{"approved": true, "mode": string(core.PermManual), "message": "The user approved your plan. Plan mode is off; each edit asks the user first." + noted + edited + carryOutPlan}}
			case planKeep, "":
				if comments != "" {
					return errorResult("The user did not approve the plan yet. %s\n%s%s\nRevise the plan (do not carry it out yet) and present it again.", PlanCommentsHead, comments, edited)
				}
				r := errorResult("The user wants to keep planning. Do not carry the plan out; wait for their feedback.%s", edited)
				r.stop = true
				return r
			default:
				// "Type something else": feedback on the plan.
				return errorResult("The user did not approve the plan yet. Their feedback: %s%s%s\nRevise the plan (do not carry it out yet) and present it again.", a, noted, edited)
			}
		},
	}
}

// planMoved is how a turn ends whose plan goes on in a new conversation.
const planMoved = "The user approved the plan. It is carried out in a new conversation, which starts with nothing but the plan."

// changedPlan tells the model of a plan that the person changed; "" when it
// is the model's own.
func changedPlan(plan, own string) string {
	if plan == "" || plan == strings.TrimSpace(own) {
		return ""
	}
	return changedPlanHead + plan + "\n\n"
}

// PlanCommentsHead comes before the person's comments on lines of a plan.
const PlanCommentsHead = "The user's comments on lines of the plan:"

const (
	planNotes       = "\n" + PlanCommentsHead + "\n"
	changedPlanHead = "\nThe user changed the plan before answering. This version replaces yours:\n\n"
	carryOutPlan    = " Carry out the plan now."
)

// planIn is the person's version of the plan in what the model was told, "" when
// it is the model's own.
func planIn(message string) string {
	_, plan, _ := strings.Cut(message, changedPlanHead)
	return strings.TrimSpace(strings.TrimSuffix(plan, carryOutPlan))
}

// ChangedPlanIn is the person's version of a plan in a result of
// exit_plan_mode, whatever they answered, "" when they changed nothing.
func ChangedPlanIn(result string) string {
	var res struct{ Message, Error string }
	if json.Unmarshal([]byte(result), &res) != nil {
		res.Message = result
	}
	plan, _, _ := strings.Cut(planIn(res.Message+res.Error), "\n\n\nRevise the plan (")
	return strings.TrimSpace(plan)
}

// planNotesIn are the comments in what the model was told of an approved plan,
// with their heading, "" without any.
func planNotesIn(message string) string {
	message, _, _ = strings.Cut(message, changedPlanHead)
	_, notes, ok := strings.Cut(strings.TrimSuffix(message, carryOutPlan), planNotes)
	if !ok {
		return ""
	}
	return "\n" + planNotes + strings.TrimSpace(notes)
}

// planReminder tells the model it is in plan mode.
const planReminder = "<system-reminder>\nPlan mode is on. The user wants you to research and plan, not to act: do not edit files or run commands that change anything (such tool calls are refused; tests and builds that tell you something for the plan may run, when they are allowed). Read code, search, and ask questions as needed. When your plan is ready, present it with exit_plan_mode; if the task needs no changes, just answer.\n</system-reminder>"
