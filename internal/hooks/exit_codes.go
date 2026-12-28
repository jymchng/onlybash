package hooks

import (
	"strings"

	"github.com/jymchng/onlybash/internal/sandbox"
)

// besideCode reads the JSON object that a command printed although it did not
// end with exit code 0. ok is false without one, or when it cannot be used:
// then the exit code alone counts.
func besideCode(h Handler, tool string, res *sandbox.ExecResult) (ans answer, ok bool) {
	if res.ExitCode == 0 || !strings.HasPrefix(strings.TrimSpace(res.Stdout), "{") ||
		h.Event == SessionEnd || h.Event == Setup || h.Event == WorktreeCreate || h.Event == WorktreeRemove || silent(h.Event) {
		return answer{}, false
	}
	ans, err := readAnswer(h.Event, tool, res.Stdout)
	if err != nil || ans.action != "" { // an elicitation is answered with exit code 0 only
		return answer{}, false
	}
	return ans, true
}

// noScript reports whether an exit code 2 is an interpreter's, for a script
// that is not there. It would keep an agent at work that cannot repair it.
func noScript(event string, res *sandbox.ExecResult) bool {
	if event != Stop && event != SubagentStop && event != TaskCompleted && event != TeammateIdle || strings.TrimSpace(res.Stdout) != "" {
		return false
	}
	said := strings.ToLower(res.Stderr)
	return strings.Contains(said, "no such file") || strings.Contains(said, "can't open")
}

// endsTurn reports whether "continue": false of the event ends the turn, with
// whatever else its hooks decide.
func endsTurn(event string) bool {
	switch event {
	case PreToolUse, PermissionRequest, PostToolUse, PostToolUseFailure, UserPromptSubmit, UserPromptExpansion, Stop, SubagentStop:
		return true
	}
	return false
}
