package runtime

import (
	"slices"

	"github.com/jymchng/onlybash/internal/core"
)

// switchToAuto is the answer to the question about a command that says yes to
// this one and turns auto mode on, as Claude Code's.
const switchToAuto = "Yes, and switch to auto mode"

// offerAuto adds switchToAuto to the question about a command, before its No,
// and reports whether it did. ruled is set when an ask rule or a hook wants
// the question: auto mode would go on asking. A subagent has a mode of its
// own, so there the answer would change another one than the person sees.
// Commands that no mode allows by itself have questions of their own
// (askOnce), without it.
func offerAuto(cfg *Config, q *core.Question, class permClass, ruled bool) bool {
	if class != permExec || ruled || cfg.NoAuto || cfg.Session == nil || cfg.Modes == nil || isSubagent(cfg) {
		return false
	}
	if m := effectiveMode(cfg); m != core.PermManual && m != core.PermAcceptEdits {
		return false
	}
	if !cfg.Modes.OverridesCeiling(cfg.Session.ID) && core.NarrowPermissionMode(core.PermAuto, cfg.ModeCeiling) != core.PermAuto {
		return false // the phase of a workflow does not allow it
	}
	q.Options = slices.Insert(q.Options, len(q.Options)-1, core.QuestionOption{Label: switchToAuto})
	return true
}
