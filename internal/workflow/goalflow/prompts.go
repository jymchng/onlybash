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
		what = "Work toward the current goal. Add discovered work with append_goal or insert_goal (no phase change); list_goals shows the list again. When the current goal is implemented, call goal_implemented(summary, files) with what you did and the files you changed."
	case VerifyGoal:
		what = "Check that the current goal is actually satisfied: inspect the result, run tests or commands, gather concrete evidence. Then call verify_goal(satisfied, evidence). satisfied=false sends the goal back to implementation with your evidence."
	case Summarize:
		what = "Write a concise summary that distinguishes verified, skipped and deleted goals and names every file affected, then call complete_workflow(summary, files)."
	}
	return fmt.Sprintf("[goal-flow phase: %s]\nYou are in the %s phase. %s\nOnly a successful %s call ends this phase. You must call it.", s, strings.ToUpper(string(s)), what, p.call)
}

// systemPrompt is the task's append_system_prompt: contract, intent, phase.
func systemPrompt(intent string, s State) string {
	return Contract + "\n\nIntent: " + oneLine(intent) + "\n\n" + phasePrompt(s)
}

// reminder is the input of a retry: the phase did not end.
func reminder(s State, attempt, maxAttempts int) string {
	return fmt.Sprintf("[goal-flow] The %s phase has not ended: no successful %s call was recorded (attempt %d of %d). Text such as \"done\" does not change the phase. Finish any remaining work of this phase, then call %s.",
		s, phases[s].tool, attempt, maxAttempts, phases[s].call)
}
