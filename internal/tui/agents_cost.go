package tui

import (
	"maps"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// noteCost reads what the agent's task has cost from one of its events. The
// map is copied: snapshots of the entry are read elsewhere at the same time.
func (e *subagentEntry) noteCost(task string, ev *core.Event) {
	usd, ok := ev.Data["cost_usd"].(float64)
	if budget, is := ev.Data["budget"].(map[string]any); is {
		usd, ok = budget["used_cost"].(float64)
		if n, is := budget["used_tokens"].(float64); is && int64(n) > e.Tokens {
			e.Tokens = int64(n)
		}
	}
	if !ok || usd <= e.costs[task] {
		return
	}
	e.costs = maps.Clone(e.costs)
	if e.costs == nil {
		e.costs = map[string]float64{}
	}
	e.costs[task] = usd
}

// cost is what the agent has cost, with the turns in which it went on.
func (e subagentEntry) cost() (usd float64) {
	for _, c := range e.costs {
		usd += c
	}
	return usd
}

// agentsCost is what the subagents and workflows of this conversation cost.
func agentsCost(m *model) (usd float64) {
	for _, e := range m.subagents {
		if !e.Created.Before(m.launched) {
			usd += e.cost()
		}
	}
	return usd
}

// sessionCostText is the cost of the conversation, with that of its agents,
// which is no part of any turn's.
func sessionCostText(m *model) string {
	agents := agentsCost(m)
	text := costText(m.sessCost+agents, m.sessTokens)
	if agents > 0 {
		text += " · " + i18n.F("%s of it by agents", Dollars(agents))
	}
	return text
}
