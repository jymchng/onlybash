package tui

// /list-agents: who a message can reach, by the names to use for them.

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
)

// maxListedSessions bounds /list-agents' other sessions, the newest first.
const maxListedSessions = 20

// agentsListedMsg carries the sessions for /list-agents.
type agentsListedMsg struct {
	sessions []hubSession
	err      error
}

func (m *model) listAgentsCommand() tea.Cmd {
	c, current := m.opts.Client, m.sessionID
	if c == nil {
		m.sessionReply("/list-agents", i18n.T("No server to ask."), true)
		return nil
	}
	known := make(map[string]bool, len(m.agentNames))
	for id := range m.agentNames {
		known[id] = true
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		sessions, _, err := fetchHubSessions(ctx, c, current, known, "")
		return agentsListedMsg{sessions: sessions, err: err}
	}
}

func (m *model) applyAgentsListed(msg *agentsListedMsg) {
	if msg.err != nil {
		m.sessionReply("/list-agents", m.errText(msg.err, "/list-agents"), true)
		return
	}
	var b textBuilder
	if m.sessionID != "" {
		b.WriteString(i18n.T("This session: ") + firstNonEmptyStr(oneLine(m.opts.SessionTitle), i18n.T("(no name; /rename gives it one)")) + " · " + m.sessionID + "\n")
	}
	if len(m.subagents) > 0 {
		b.WriteString(i18n.T("Subagents"))
		for _, a := range m.subagents {
			b.WriteString("\n  " + firstNonEmptyStr(oneLine(a.Name), a.AgentID) + " · " + stateWord(strings.ToLower(string(a.State))))
			if a.Brief != "" {
				b.WriteString(" · " + oneLine(a.Brief))
			}
		}
		b.WriteString("\n")
	}
	var rows []string
	for _, h := range msg.sessions {
		if h.Current || h.SessionID == "" || h.SessionID == m.sessionID {
			continue
		}
		name := hubDisplayName(h)
		if h.Title == "" && h.Brief != "" && strings.HasPrefix(h.Name, "onlybash-cli") { // so are all without a name of their own
			name = "“" + ansi.Truncate(h.Brief, 40, "…") + "”"
		}
		if h.Host != "" {
			name = h.Host + ":" + name
		}
		state := i18n.T("idle")
		switch {
		case h.Unreachable:
			state = i18n.T("offline")
		case h.TaskID != "" && !h.State.Terminal():
			state = i18n.T("working")
		}
		row := name + " · " + state + " · " + h.SessionID
		if h.Directory != "" {
			row += " · " + oneLine(h.Directory)
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		b.WriteString(i18n.T("No other sessions."))
	} else {
		b.WriteString(i18n.T("Other sessions"))
		for i, r := range rows {
			if i == maxListedSessions {
				b.WriteString("\n  " + i18n.F("… %d more (onlybash sockets)", len(rows)-i))
				break
			}
			b.WriteString("\n  " + r)
		}
	}
	m.sessionReply("/list-agents", b.String(), false)
}
