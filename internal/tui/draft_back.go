package tui

import (
	"time"

	"github.com/jymchng/onlybash/internal/i18n"
)

// draftBack puts a stashed draft (ctrl+s) back into the prompt once Enter has
// sent what was typed in its place, as Claude Code 2.1.355 does. was is the
// model before that key. A "!" line waits for ctrl+s, as there: what the
// person types next would run in the shell.
func (m *model) draftBack(was *model) {
	if m.stashedDraft == nil || was.stashedDraft == nil || m.stashedShell || m.question != nil || m.confirming() || !was.hasDraft() || m.hasDraft() {
		return
	}
	m.toggleDraftStash()
	m.toast, m.toastUntil = i18n.T("draft restored"), time.Now().Add(3*time.Second)
}
