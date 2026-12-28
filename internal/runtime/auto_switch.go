package runtime

import (
	"slices"

	"github.com/jymchng/onlybash/internal/core"
)

// switchToAuto is Claude Code's choice at a command's question in manual and
// accept-edits mode. Whether a script changes files of the project only cannot
// be read off its text (research/claude-code-gaps/scripts-that-edit.md), so
// for someone who is asked about each of them this is the way out.
const switchToAuto = "Yes, and switch to auto mode"

// offerAuto adds it before "No". Not in a subagent: its mode is its own, and
// the conversation's would stay.
func offerAuto(cfg *Config, class permClass, q *core.Question) {
	mode := effectiveMode(cfg)
	if class != permExec || cfg.NoAuto || cfg.Judge == nil || cfg.Session == nil || isSubagent(cfg) ||
		mode != core.PermManual && mode != core.PermAcceptEdits {
		return
	}
	q.Options = slices.Insert(q.Options, len(q.Options)-1, core.QuestionOption{
		Label: switchToAuto, Description: "a model checks what comes next, and you are asked less",
	})
}
