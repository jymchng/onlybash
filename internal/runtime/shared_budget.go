package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// A dollar budget holds for the whole work of a turn (card #470): what its
// subagents spend, at any depth and also after the turn, counts for it, and
// all of them stop once it is used up, whatever they are doing. As Claude
// Code's --max-budget-usd.

type budgetKey struct{}

// BudgetOf is the budget from which the work of ctx is paid, nil for none.
func BudgetOf(ctx context.Context) *BudgetMeter {
	m, _ := ctx.Value(budgetKey{}).(*BudgetMeter)
	return m
}

// PaidFrom has the work of ctx paid from m, nil for none.
func PaidFrom(ctx context.Context, m *BudgetMeter) context.Context {
	return context.WithValue(ctx, budgetKey{}, m)
}

// withBudget makes the run's budget the one of the agents it starts: its own,
// or else the one it works within. Without either, they have none, whatever
// ctx was made from.
func withBudget(ctx context.Context, m *BudgetMeter) context.Context {
	if _, limit := m.budget(); limit <= 0 {
		m = m.above()
	}
	return PaidFrom(ctx, m)
}

// spent is budget, and right also when the run is over and later turns of the
// conversation have spent more.
func (m *BudgetMeter) spent() (used, limit float64) {
	used, limit = m.budget()
	if m.session != nil && m.session.Total != nil {
		used = max(used, m.session.Total())
	}
	return used, limit
}

// join lets a run of an agent end with the budgets that it works within; the
// function that it returns takes it out again.
func (m *BudgetMeter) join(end context.CancelCauseFunc) (leave func()) {
	for up := m; up != nil; up = up.within {
		up.mu.Lock()
		if up.agents == nil {
			up.agents = map[*context.CancelCauseFunc]struct{}{}
		}
		up.agents[&end] = struct{}{}
		up.mu.Unlock()
	}
	return func() {
		for up := m; up != nil; up = up.within {
			up.mu.Lock()
			delete(up.agents, &end)
			up.mu.Unlock()
		}
	}
}

// endAgents ends the agents that work within a budget that is used up.
func (m *BudgetMeter) endAgents(why string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for end := range m.agents {
		(*end)(errs.Errorf("%w: %s", ErrBudgetExceeded, why))
	}
}

// addAgent counts a reply of a subagent for each budget it works within, and
// returns the first that it breaks.
func (m *BudgetMeter) addAgent(usd float64) (err error) {
	for ; m != nil; m = m.within {
		m.mu.Lock()
		m.agentCost += usd
		m.mu.Unlock()
		used, limit := m.spent()
		if used > limit {
			m.endAgents(m.usedUp(used, limit))
			if err == nil {
				err = errs.Errorf("%w: %s", ErrBudgetExceeded, m.usedUp(used, limit))
			}
			continue
		}
		m.warn(used, limit)
	}
	return err
}

// exhausted says that a budget the run works within is used up, "" for none.
func (m *BudgetMeter) exhausted() string {
	for up := m.above(); up != nil; up = up.above() {
		if used, limit := up.spent(); used >= limit {
			return up.usedUp(used, limit)
		}
	}
	return ""
}

// warn tells the person once that 80% of the budget is spent. Nothing puts it
// into the conversation.
func (m *BudgetMeter) warn(used, limit float64) {
	if limit <= 0 || used < 0.8*limit {
		return
	}
	if m.news("cost") && m.tell != nil {
		m.tell("budget.warning", map[string]any{"used_cost": used, "max_cost": limit, "session": m.session != nil})
	}
}

// warnEarlier is warn at the start of a turn: what subagents, /compact and
// goal checks spent since the turn before may have come near the budget when
// no run was there to say it.
func (m *BudgetMeter) warnEarlier() {
	used, limit := m.budget()
	if m.session == nil || used < 0.8*limit {
		return
	}
	if used >= limit || m.session.Told == nil || m.session.Told() {
		m.news("cost")
		return
	}
	m.warn(used, limit)
}

// usedUp says that the budget is used up, and how to go on.
func (m *BudgetMeter) usedUp(used, limit float64) string {
	if m.session != nil {
		return fmt.Sprintf("this conversation cost $%.4f of its %s (setting defaultSessionBudgetUsd). To go on, raise it with “onlybash config set defaultSessionBudgetUsd AMOUNT”, or start a new conversation", used, LimitText(limit))
	}
	return fmt.Sprintf("this turn cost $%.4f, with its subagents, of its %s (--max-budget-usd, or the max_budget of the agent or task). To go on, send “continue”, which starts a turn with the whole budget, or raise it", used, LimitText(limit))
}

// LimitText is an amount that a person set: in cents, unless it has parts of one.
func LimitText(usd float64) string {
	text := fmt.Sprintf("$%.2f", usd)
	if fmt.Sprintf("%.4f", usd) != text[1:]+"00" {
		text = fmt.Sprintf("$%.4f", usd)
	}
	return text
}

// limitReached is the end of a turn at its limits. The dollar budget says
// itself how to go on, and comes last or alone.
func limitReached(breaches []string) error {
	text := strings.Join(breaches, ", ")
	if !strings.Contains(text, "To go on") {
		text += ". To go on, send “continue”, which starts a turn with the whole limit, or raise it"
	}
	return errs.Errorf("%w: %s", ErrBudgetExceeded, text)
}
