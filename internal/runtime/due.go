package runtime

import "strings"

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

// withDue is the last answer after those that were kept.
func (st *runState) withDue(text string) string {
	if len(st.due) == 0 {
		return text
	}
	return strings.Join(append(st.due, text), "\n\n")
}
