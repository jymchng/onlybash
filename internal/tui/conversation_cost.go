package tui

import (
	"context"
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// paidSum is what the server has counted for the conversation: turns, agents,
// workflows, goal checks, titles, and what was asked beside it. The terminal
// sees only some of them, and those here only since it has been open.
type paidSum struct {
	session string
	sum     *core.SpendingGroup // nil until the first answer
	local   float64             // seenCost when it was asked for
	asked   paidMark            // when it was last asked for
	asides  int                 // answers of /btw and /recap: they cost, and say not how much
	busy    bool
}

// paidMark is what changes when something was paid.
type paidMark struct {
	session string
	seen    float64
	turns   int
	asides  int
	settled int // agents that have ended
}

type paidMsg struct {
	session string
	local   float64
	sum     *core.SpendingGroup
	err     error
}

func paidOf(m *model) *paidSum {
	if m.aside == nil {
		return nil
	}
	return &m.aside.paid
}

// seenCost is what this terminal has seen being paid since it was opened.
func seenCost(m *model) float64 { return m.sessCost + agentsCost(m) }

// conversationCost is what the conversation has cost, and how many tokens of
// it had no price. Until the server has counted the newest replies, what the
// terminal saw of them is added.
func conversationCost(m *model) (usd float64, unpriced int64) {
	seen, p := seenCost(m), paidOf(m)
	if p == nil || p.sum == nil || p.session != m.sessionID || p.sum.Tokens == 0 {
		return seen, 0
	}
	if p.sum.CostUSD != nil {
		usd = *p.sum.CostUSD
	}
	return usd + max(0, seen-p.local), p.sum.UnpricedTokens
}

// paidDue asks for the sum once something new was paid.
func (m *model) paidDue() tea.Cmd {
	p := paidOf(m)
	if p == nil || m.opts.Client == nil || m.sessionID == "" || p.busy {
		return nil
	}
	now := paidMark{session: m.sessionID, seen: seenCost(m), turns: m.sessTurns, asides: p.asides}
	for _, e := range m.subagents {
		if !e.live() {
			now.settled++
		}
	}
	if now == p.asked || p.asked.session != now.session && now == (paidMark{session: now.session, asides: p.asides}) && m.startSource != "resume" {
		return nil // or nothing was paid here yet
	}
	p.asked, p.busy = now, true
	c := m.opts.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		sum, err := c.ConversationSpending(ctx, now.session)
		return paidMsg{session: now.session, local: now.seen, sum: sum, err: err}
	}
}

func (m *model) applyPaid(msg paidMsg) tea.Cmd {
	p := paidOf(m)
	p.busy = false
	if msg.err != nil || msg.session != m.sessionID {
		return nil
	}
	before, _ := conversationCost(m)
	p.session, p.sum, p.local = msg.session, msg.sum, msg.local
	if after, _ := conversationCost(m); math.Abs(after-before) < 1e-9 {
		return nil
	}
	return m.statusLineSoon()
}

// asidePaid notes an answer of /btw or /recap.
func (m *model) asidePaid() {
	if p := paidOf(m); p != nil {
		p.asides++
	}
}

// sessionCostText is the cost of the conversation, what of it was its agents',
// and what is not in it.
func sessionCostText(m *model) string {
	usd, unpriced := conversationCost(m)
	text := costText(usd, max(m.sessTokens, unpriced))
	if agents := agentsCost(m); agents > 0 {
		text += " · " + i18n.F("%s of it by agents", Dollars(agents))
	}
	if usd > 0 && unpriced > 0 {
		text += " · " + i18n.F("without %s tokens that have no price", humanTokens(unpriced))
	}
	return text
}

// sessionTokensText is how many tokens the conversation used. Before the
// server has said it, it is what the turns here used.
func sessionTokensText(m *model) string {
	if p := paidOf(m); p != nil && p.sum != nil && p.session == m.sessionID && p.sum.Tokens > 0 {
		return i18n.F("%s tokens · %s without the prompt cache", humanTokens(p.sum.Tokens), humanTokens(p.sum.InputTokens+p.sum.OutputTokens))
	}
	return i18n.F("%s tokens without the prompt cache", humanTokens(m.sessTokens))
}
