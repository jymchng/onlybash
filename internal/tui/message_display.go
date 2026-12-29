package tui

import (
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

// ShownDelta is what a person sees of a model.delta event: its text, or what a
// MessageDisplay hook wants there. other: a hook changed it. The task's output
// and the transcript have the text itself.
func ShownDelta(ev *core.Event) (text string, other bool) {
	if s, ok := ev.Data["display"].(string); ok {
		return s, true
	}
	text, _ = ev.Data["text"].(string)
	return text, false
}

// answerText is what addAnswer grows m.answer in.
type answerText struct {
	strings.Builder
	other bool // a hook changed it: the turn's output is not what was shown
}

// showDelta adds a piece of the answer. The verbose view shows the text itself.
func (m *model) showDelta(ev *core.Event) {
	text, other := ShownDelta(ev)
	if other && m.expandTools {
		text, _ = ev.Data["text"].(string)
		other = false
	}
	m.addAnswer(text)
	if other {
		m.answerBuf.other = true
	}
}

// shownInstead is the answer on the screen when a hook changed it.
func (m *model) shownInstead() (string, bool) {
	if m.answerBuf == nil || !m.answerBuf.other || m.answerBuf.String() != m.answer {
		return "", false
	}
	return m.answer, true
}
