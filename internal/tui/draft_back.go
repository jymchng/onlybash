package tui

import (
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/i18n"
)

// draftBack puts a stashed draft (ctrl+s) back into the prompt once Enter has
// sent what was typed in its place, as Claude Code 2.1.355 does. was is the
// model before that key. A "!" line or a command waits for ctrl+s, as there:
// what the person types next would run with it.
func (m *model) draftBack(was *model) {
	if m.stashedDraft == nil || was.stashedDraft == nil || m.stashedShell || strings.HasPrefix(strings.Join(m.stashedDraft, ""), "/") || m.question != nil || m.confirming() || !was.hasDraft() || m.hasDraft() {
		return
	}
	m.toggleDraftStash()
	m.toast, m.toastUntil = i18n.T("draft restored"), time.Now().Add(3*time.Second)
}
