package tui

import (
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// signInPlace is the other computer whose OnlyBash calls the MCP servers of
// this conversation, "" for this one. A sign-in belongs there: one here would
// leave the token on this computer, where that call never looks.
func (m *model) signInPlace() string {
	if c := m.opts.Client; c != nil && c.RemoteHost() != "" {
		return c.RemoteHost()
	}
	if m.opts.RemoteServer {
		return i18n.T("the server's computer")
	}
	return ""
}

func signInThere(place, name string) string {
	return i18n.F("The sign-in belongs on %s, which calls this server. Run there: onlybash mcp login --paste %s", place, shownText(name))
}

// signInNote says, before the person answers, where to sign in.
func (m *model) signInNote(q *core.Question) string {
	place := m.signInPlace()
	if place == "" || !asksSignIn(q) {
		return ""
	}
	return signInThere(place, q.From) + i18n.T(". Then choose the first answer: the call goes out once more.")
}

// signInLabel is the text of an answer: no browser opens for one there.
func (m *model) signInLabel(q *core.Question, label, said string, say tongue) string {
	if label == core.AnswerSignIn && m.signInNote(q) != "" {
		return say.say(i18n.Mark("I have signed in there"))
	}
	return said
}

// signInElsewhere keeps /mcp from signing in or out here for another computer.
func (m *model) signInElsewhere(name string, out bool) bool {
	place := m.signInPlace()
	if place == "" {
		return false
	}
	m.mcpPanel.err = signInThere(place, name) + i18n.T(", then Reconnect.")
	if out {
		m.mcpPanel.err = i18n.F("The login is on %s. Run there: onlybash mcp logout %s", place, shownText(name))
	}
	return true
}
