package core

import "strings"

// Some prompts that a client sends hold more than the person wrote. Each kind
// starts with words of its own, so that the rest can be told from theirs, also
// in turns of older versions.
const (
	// ShellTurnHead starts a "!" command with its output: the command is
	// between ShellTurnCommand and the closing tag.
	ShellTurnHead    = "The user ran a command in their shell (shell mode):\n"
	ShellTurnCommand = "<bash-input>"
	ShellTurnEnd     = "</bash-input>"

	// DebugTurnHead starts /debug: what the person says is wrong, after
	// DebugTurnSays, and the end of the logs, after DebugTurnRest.
	DebugTurnHead = "Something is wrong in this OnlyBash session, and the person asks you to find out what."
	DebugTurnSays = " They say: "
	DebugTurnRest = "\nBelow is the end of its logs, "

	// GoalTurnHead starts what /goal sends after a check: the person's goal,
	// up to GoalTurnRest, and what the model that checked says is missing.
	GoalTurnHead = "Goal check: «"
	GoalTurnRest = "» is not met yet: "
)

// MetaGoal is the task metadata key with the /goal of an onlybash -p run: the
// run does not end before a check says that the goal is met, or cannot be.
const MetaGoal = "goal"

// GoalTurn tells the agent what a check of goal found missing.
func GoalTurn(goal, reason string) string {
	return GoalTurnHead + goal + GoalTurnRest + strings.TrimSpace(reason) + " Keep working toward it and stop when it is met."
}

// PersonsWords is a prompt that a person sent, without what they did not write
// in it: the output of a "!" command, the logs of /debug, the reason of a goal
// check. Each is cut at the first mark that ends the person's part, so nothing
// that came from elsewhere can be in the result.
func PersonsWords(input string) string {
	if rest, ok := strings.CutPrefix(input, ShellTurnHead); ok {
		rest, _ = strings.CutPrefix(rest, ShellTurnCommand)
		command, _, ok := strings.Cut(rest, ShellTurnEnd)
		if !ok {
			command = ""
		}
		return "(The person ran a command in their own shell. Its output is left out here: they did not write it.)\n! " + command
	}
	if rest, ok := strings.CutPrefix(input, DebugTurnHead); ok {
		rest, _, _ = strings.Cut(rest, DebugTurnRest)
		return strings.TrimSpace("/debug " + strings.TrimPrefix(rest, DebugTurnSays))
	}
	if rest, ok := strings.CutPrefix(input, GoalTurnHead); ok {
		if goal, _, ok := strings.Cut(rest, GoalTurnRest); ok {
			return "/goal " + goal
		}
	}
	return input
}
