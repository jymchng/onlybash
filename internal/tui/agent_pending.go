package tui

// Pending prompts for a viewed agent: a message typed while a subagent is
// working is posted to its running turn (POST …/messages) and drawn under the
// child's conversation with the same "Queued" block main uses, until the
// child's user.message event marks it read. This keeps the subagent view
// identical to the foreground one.

import (
	"strings"

	"github.com/jymchng/onlybash/internal/i18n"
)

// hasAgentPending reports whether the viewed agent has prompts its turn has
// not read yet.
func (m *model) hasAgentPending() bool {
	return m.view != nil && len(m.view.pending) > 0
}

// addAgentPending records a prompt posted to the viewed agent's turn.
func (m *model) addAgentPending(id, text string) {
	if m.view == nil {
		m.view = &agentView{}
	}
	m.view.pending = append(m.view.pending, postedMsg{id: id, text: text})
}

// clearAgentPending drops prompts the child's turn has read (by id).
func (m *model) clearAgentPending(ids []string) {
	if m.view == nil || len(m.view.pending) == 0 {
		return
	}
	taken := map[string]bool{}
	for _, id := range ids {
		taken[id] = true
	}
	out := m.view.pending[:0]
	for _, p := range m.view.pending {
		if !taken[p.id] {
			out = append(out, p)
		}
	}
	m.view.pending = out
}

// renderAgentPending draws the pending prompts under the agent's conversation,
// in main's "Queued" style, when the child is live and something is waiting.
func (m *model) renderAgentPending() string {
	if m.view == nil || len(m.view.pending) == 0 {
		return ""
	}
	st := m.styles
	var b textBuilder
	for _, p := range m.view.pending {
		b.WriteString(strings.TrimRight(m.userTurn(p.text), "\n") + "\n")
	}
	b.WriteString(layoutText(st.dim.Render("  ⎿  "+i18n.T("Queued · ctrl+x ctrl+s to send now"))+"\n", m.contentWidth()))
	return b.String()
}
