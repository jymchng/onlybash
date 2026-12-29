package tui

import (
	"slices"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// noteLostShells tells of what ran in the background and is unknown to the
// server now: its daemon was killed, and they ended with it. Without a row
// they only vanished from the footer (card #505).
func (m *model) noteLostShells(now []client.Shell) {
	for _, s := range m.shells {
		if !s.Background || s.State != "running" || m.shellSeen[s.ID] || slices.ContainsFunc(now, func(n client.Shell) bool { return n.ID == s.ID }) {
			continue
		}
		if m.shellSeen == nil {
			m.shellSeen = map[string]bool{}
		}
		m.shellSeen[s.ID] = true
		text := i18n.F("Background command %q ended with the OnlyBash daemon", s.Title())
		if s.Workflow != nil {
			text = i18n.F("Workflow %q ended with the OnlyBash daemon · its finished agents are kept: ask to go on with it", s.Workflow.Name)
		}
		m.addNotice(noticeRow(&m.opts, core.Notice{Text: text, State: "failed"}) + "\n")
	}
}
