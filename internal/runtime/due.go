package runtime

import (
	"slices"
	"strings"
)

// A subagent's parent gets its last answer. A message that comes while the
// model writes that answer has it go on and answer the message, too, and then
// the parent got that alone: the work it had asked for was done, and its answer
// was heard by nobody.

// keepForParent keeps text, an answer that was complete when somebody wrote. One
// that only says that agents of its own are at work is none.
func (st *runState) keepForParent(cfg *Config, text string) {
	if isSubagent(cfg) && strings.TrimSpace(text) != "" && cfg.Shells.Awaited(cfg.Session.ID) == 0 {
		st.due = append(st.due, text)
	}
}

// withDue is the last answer after those that were kept. One that the last
// repeats, as a model does that answers both at once, is left out: the parent
// reads it once.
func (st *runState) withDue(text string) string {
	if len(st.due) == 0 {
		return text
	}
	parts := st.due
	for i, have := len(parts)-1, plainLines(text); i >= 0; i-- {
		own := plainLines(parts[i])
		if !hasLines(have, own) {
			have = append(own, have...)
			continue
		}
		parts = slices.Delete(slices.Clone(parts), i, i+1)
	}
	return strings.Join(append(slices.Clone(parts), text), "\n\n")
}

// plainLines are the lines of s that say something, without case and spacing.
func plainLines(s string) (out []string) {
	for l := range strings.Lines(s) {
		if l = strings.ToLower(strings.Join(strings.Fields(l), " ")); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// hasLines reports whether all lines of part stand in whole, in their order.
func hasLines(whole, part []string) bool {
	for _, l := range whole {
		if len(part) > 0 && l == part[0] {
			part = part[1:]
		}
	}
	return len(part) == 0
}
