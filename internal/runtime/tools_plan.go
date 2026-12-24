package runtime

// exit_plan_mode, Claude Code's ExitPlanMode: in plan mode the agent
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
)

type exitPlanArgs struct {
	Plan string `json:"plan"`
}

func (e *EngineImpl) exitPlanModeTool(cfg *Config) tool {
	return tool{
		schema: model.ToolSchema{
			Name: "exit_plan_mode",
			Description: "Present your plan to the user and ask to leave plan mode. Use it only in plan mode, when the plan for a task that changes code is ready; not for research-only tasks, where you simply answer.\n" +
				"- The plan should be concise and concrete: what you will change, in which files, and how you will check it.\n" +
				"- If the user approves, plan mode ends and you carry out the plan. If not, keep researching and refine the plan; ask the user if something is unclear.",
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
			if permissionMode(cfg) != core.PermPlan {
				return errorResult("plan mode is not on; carry on with the task")
			}
			q := core.Question{
				Kind:     core.QuestionPlan,
				Header:   "Plan",
				Question: "Here is OnlyBash's plan:\n\n" + strings.TrimSpace(args.Plan) + "\n\nWould you like to proceed?",
				Options: []core.QuestionOption{
					{Label: planAcceptEdits, Description: "Leave plan mode; file edits run without asking"},
					{Label: planManual, Description: "Leave plan mode; each edit asks first"},
					{Label: planKeep, Description: "Stay in plan mode"},
				},
			}
			answers, err := cfg.Ask(ctx, []core.Question{q})
			if err != nil {
				if errors.Is(err, ErrDeclined) {
					r := errorResult("The user did not approve the plan. Stay in plan mode and wait for the user to say what to change.")
					r.stop = true
					return r
				}
				return errorResult("%v", err)
			}
			switch a := answers[q.Question]; a {
			case planAcceptEdits:
				e.setPermissionMode(cfg, core.PermAcceptEdits)
				return toolResult{Data: map[string]any{"approved": true, "mode": string(core.PermAcceptEdits), "message": "The user approved your plan. Plan mode is off and file edits are accepted automatically. Carry out the plan now."}}
			case planManual:
				e.setPermissionMode(cfg, core.PermManual)
				return toolResult{Data: map[string]any{"approved": true, "mode": string(core.PermManual), "message": "The user approved your plan. Plan mode is off; each edit asks the user first. Carry out the plan now."}}
			case planKeep, "":
				r := errorResult("The user wants to keep planning. Stay in plan mode and wait for their feedback.")
				r.stop = true
				return r
			default:
				// "Type something else": feedback on the plan.
				return errorResult("The user did not approve the plan yet. Their feedback: %s\nRevise the plan (still in plan mode) and present it again.", a)
			}
		},
	}
}

// planReminder tells the model it is in plan mode.
const planReminder = "<system-reminder>\nPlan mode is on. The user wants you to research and plan, not to act: do not edit files or run commands that change anything (such tool calls are refused). Read code, search, and ask questions as needed. When your plan is ready, present it with exit_plan_mode; if the task needs no changes, just answer.\n</system-reminder>"
