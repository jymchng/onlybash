package goalflow

import (
	"fmt"
	"strings"
)

// Contract is the stable part of every phase's system prompt: identical in
// every phase and run except for the intent line, and first, so prompt
// caching keeps it (019 §4). Listed in docs/prompts.md.
const Contract = `[goal-flow contract]
You are running goal-flow: the person's intent is clarified, turned into an ordered goal list, each goal is implemented and then verified, and the run ends with a summary.
A phase changes only when its transition tool succeeds. Text such as "done" or "finished" never changes the phase: call the tool.
When required information is missing or ambiguous, ask the person with ask_user_question and wait for the answer; do not guess over a material ambiguity.
Goal list: during implementation and verification, record necessary work the list lacks with append_goal(goal) or insert_goal(index, goal). These keep the current goal and phase; continue the current goal afterwards. Refer to goals by their exact goal_id as the list shows it.
Phase controls: when the plan must change, use postpone_goal, skip_goal, bring_forward_goal or delete_goal with the exact goal_id and a short reason. A control of the current goal is applied when the turn ends: after it, start no new work. A control of another goal changes the plan at once and the current goal continues.
Work within the session's folder, permissions and tools, as for any prompt.`

// phasePrompt is the dynamic part, opening with the marker line tests and
// logs key on.
func phasePrompt(s State) string {
	p := phases[s]
	var what string
	switch s {
	case Clarify:
		what = "Ask as many focused questions as the intent needs, one decision at a time, until it is unambiguous; if it already is, ask none. Then call complete_clarification(notes) with the questions asked and the answers received (or say no questions were needed)."
	case DecideGoals:
		what = "Turn the intent and the clarification notes into an ordered list of concrete, testable goals, then call finalize_goals(goals)."
	case ImplementGoal:
		what = "Work toward the current goal. Add discovered work with append_goal or insert_goal (no phase change); list_goals shows the list again; the four controls change the plan by exact goal_id. When the current goal is implemented, call goal_implemented(summary, files) with what you did and the files you changed."
	case VerifyGoal:
		what = "Check that the current goal is actually satisfied: inspect the result, run tests or commands, gather concrete evidence. Then call verify_goal(satisfied, evidence). satisfied=false sends the goal back to implementation with your evidence."
	case Summarize:
		what = "Write the final answer to the person, then call complete_workflow(summary, files) with it as the summary. It is shown to them as your response, in Markdown, and is the only thing they are sure to read: answer the intent in full, with the results, findings and evidence they asked for, not only that the work was done. Say which goals were verified, skipped or deleted, and name every file affected."
	}
	return fmt.Sprintf("[goal-flow phase: %s]\nYou are in the %s phase. %s\nOnly a successful %s call ends this phase. You must call it.", s, strings.ToUpper(string(s)), what, p.call)
}

// systemPrompt is the task's append_system_prompt: contract, intent, phase.
func systemPrompt(intent string, s State) string {
	return Contract + "\n\nIntent: " + oneLine(intent) + "\n\n" + phasePrompt(s)
}

// reminder is the input of a retry (023 §3): after a working attempt the
// model continues; after an idle one it is told the tool was not called.
func reminder(s State, a AttemptState) string {
	call := phases[s].call
	if a.LastWorked {
		return fmt.Sprintf("[goal-flow] Continue the work (continuing, %d of %d). Call %s when this phase is complete.", a.Working+1, 3*a.IdleLimit, call)
	}
	return fmt.Sprintf("[goal-flow] You have not called %s (retry %d of %d). If the work is done, call it now; if it is not, continue the work and call it when it is. Text such as \"done\" does not change the phase.", call, a.Idle+1, a.IdleLimit)
}
