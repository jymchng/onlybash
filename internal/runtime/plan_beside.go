package runtime

// A plan beside the conversation, after Claude Code's plan sidebar: where the
// terminal shows plans there, asking for one leaves the permission mode alone.
// The agent researches with what that mode allows, and exit_plan_mode presents
// the plan just as it does in plan mode.

import "github.com/jymchng/onlybash/internal/core"

const (
	// PlanBesideKey ("true") marks the tasks of a client that shows a plan
	// beside the conversation: plan mode is not turned on for one.
	PlanBesideKey = "plan_beside"
	// PlanAskedKey ("true") marks the one task that a person asked a plan of
	// with /plan there.
	PlanAskedKey = "plan_asked"
)

const (
	planGoesOn = "Yes, and carry it out"

	planAskedNote = "\n\n<system-reminder>\nThe user wants a plan for this first. Read and research, ask the user what is unclear, then present the plan with exit_plan_mode, and carry it out once the user has approved it. The permission mode stays as it is; plan mode is not on. If the task needs no changes, just answer.\n</system-reminder>"

	planBesideOn = "The user sees your plan beside the conversation, so the permission mode stays as it is. Read and research, ask the user what is unclear, then present the plan with exit_plan_mode, and carry it out once the user has approved it."
)

// plansBeside reports that a plan is made without plan mode.
func plansBeside(cfg *Config) bool {
	return taskFlag(cfg, PlanBesideKey) && permissionMode(cfg) != core.PermPlan
}

// besideOptions are the answers to a plan made without plan mode. The first
// changes nothing about the permission mode.
func besideOptions(cfg *Config) []core.QuestionOption {
	other := core.QuestionOption{Label: planManual, Description: "Each edit asks first", Scope: core.ScopeOnce}
	if permissionMode(cfg) == core.PermManual {
		other = core.QuestionOption{Label: planAcceptEdits, Description: "File edits run without asking"}
	}
	return []core.QuestionOption{
		{Label: planGoesOn, Description: "The permission mode stays as it is"},
		other,
		{Label: planKeep, Description: "Say what to change", Scope: core.ScopeNo},
	}
}

// approvedBeside is the result of an answer that approves such a plan, nil for
// any other answer.
func (e *EngineImpl) approvedBeside(cfg *Config, answer, noted, edited string, clears bool) *toolResult {
	mode, told := permissionMode(cfg), "The permission mode is the one from before."
	switch answer {
	case planGoesOn:
	case planManual:
		mode, told = core.PermManual, "Each edit asks the user first."
	case planAcceptEdits:
		mode, told = core.PermAcceptEdits, "File edits are accepted automatically."
	default:
		return nil
	}
	if mode != permissionMode(cfg) {
		e.setPermissionMode(cfg, mode)
	}
	data := map[string]any{"approved": true, "mode": string(mode)}
	if clears {
		data["message"] = planMoved + noted + edited
		return &toolResult{stop: true, hookStop: planMoved, Data: data}
	}
	data["message"] = "The user approved your plan. " + told + noted + edited + carryOutPlan
	return &toolResult{Data: data}
}

// withPlanNote adds to the prompt that the person wants a plan first.
func withPlanNote(cfg *Config, prompt string) string {
	if taskFlag(cfg, PlanAskedKey) && plansBeside(cfg) && !isSubagent(cfg) {
		return prompt + planAskedNote
	}
	return prompt
}
