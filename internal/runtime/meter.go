package runtime

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// BudgetMeter is the default Meter. It tracks tokens, spend, turns and wall
// time against an ExecutionConfig and is safe for concurrent use.
type BudgetMeter struct {
	_         [0]func()
	mu        sync.Mutex
	exec      core.ExecutionConfig
	startedAt time.Time
	used      model.Usage
	cost      float64
	turns     int
	// What the workflow scripts that this run started used (addScript).
	scriptCost   float64
	scriptTokens int64
	session      *SessionBudget
	warned       map[string]bool // the limits that nearBudget has said
}

// SessionBudget is what a conversation may cost. Earlier is what it cost
// without the run that asks; it may grow while that runs.
type SessionBudget struct {
	LimitUSD float64
	Earlier  func() float64
	// Total is all that the conversation cost by now, whatever turns ran
	// since; nil when nobody can tell.
	Total func() float64
}

// budget is the dollar budget in force and what counts against it. A limit of
// 0 is none.
func (m *BudgetMeter) budget() (used, limit float64) {
	m.mu.Lock()
	used, limit = m.cost+m.scriptCost, m.exec.MaxBudgetUSD
	m.mu.Unlock()
	if m.session != nil {
		used, limit = m.Cost()+m.session.Earlier(), m.session.LimitUSD
	}
	return used, limit
}

// nearBudget returns what a client is told of each limit of which 80% is used
// up: of the dollars, the tokens and the time. Each is said once.
func (m *BudgetMeter) nearBudget(now time.Time) (news []map[string]any) {
	near := func(what string, used, limit float64, data map[string]any) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if limit <= 0 || used < 0.8*limit || m.warned[what] {
			return
		}
		if m.warned == nil {
			m.warned = map[string]bool{}
		}
		m.warned[what] = true
		news = append(news, data)
	}
	cost, dollars := m.budget()
	near("cost", cost, dollars, map[string]any{"used_cost": cost, "max_cost": dollars, "session": m.session != nil})
	tokens := m.Usage().Total()
	near("tokens", float64(tokens), float64(m.exec.MaxTokens), map[string]any{"used_tokens": tokens, "max_tokens": m.exec.MaxTokens})
	elapsed := int64(now.Sub(m.startedAt) / time.Second)
	near("runtime", float64(elapsed), float64(m.exec.MaxRuntimeSec), map[string]any{"elapsed_sec": elapsed, "max_runtime": m.exec.MaxRuntimeSec})
	return news
}

// sessionSpent says that the conversation's budget is used up.
func sessionSpent(used, limit float64) string {
	return fmt.Sprintf("this conversation cost $%.4f of its $%.2f (setting defaultSessionBudgetUsd). Raise the setting to go on, or start a new conversation", used, limit)
}

// NewMeter returns a meter for one run. A zero startedAt means "now".
func NewMeter(exec core.ExecutionConfig, startedAt time.Time) *BudgetMeter {
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	return &BudgetMeter{exec: exec, startedAt: startedAt}
}

var _ Meter = (*BudgetMeter)(nil)

// Add records usage and reports ErrBudgetExceeded (wrapped with detail) when
// tokens, cost or wall time exceed their limits.
func (m *BudgetMeter) Add(u model.Usage, pricing model.Pricing, now time.Time) error {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	m.mu.Lock()
	m.used.InputTokens += u.InputTokens
	m.used.OutputTokens += u.OutputTokens
	m.used.CacheRead += u.CacheRead
	m.used.CacheWrite += u.CacheWrite
	m.used.WebSearches += u.WebSearches
	m.cost += model.UsageCost(u, pricing)
	tokens := m.used.Total()
	m.mu.Unlock()
	cost, limit := m.budget()

	var breaches []string
	if m.exec.MaxTokens > 0 && tokens > m.exec.MaxTokens {
		breaches = append(breaches, fmt.Sprintf("tokens %d/%d", tokens, m.exec.MaxTokens))
	}
	if limit > 0 && cost > limit {
		text := fmt.Sprintf("cost $%.4f/$%.4f", cost, limit)
		if m.session != nil {
			text = sessionSpent(cost, limit)
		}
		breaches = append(breaches, text)
	}
	if m.exec.MaxRuntimeSec > 0 {
		limit := time.Duration(m.exec.MaxRuntimeSec) * time.Second
		if elapsed := now.Sub(m.startedAt); elapsed > limit {
			breaches = append(breaches, fmt.Sprintf("runtime %s/%s", elapsed.Round(time.Second), limit))
		}
	}
	if len(breaches) == 0 {
		return nil
	}
	return errs.Errorf("%w: %s", ErrBudgetExceeded, strings.Join(breaches, ", "))
}

// ReserveTurn increments the turn counter and returns ErrMaxTurns when the
// configured turn limit would be exceeded.
func (m *BudgetMeter) ReserveTurn() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.turns + 1
	if m.exec.MaxTurns > 0 && next > m.exec.MaxTurns {
		return errs.Errorf("%w: %d/%d", ErrMaxTurns, m.turns, m.exec.MaxTurns)
	}
	m.turns = next
	return nil
}

// Turns reports how many turns have been reserved.
func (m *BudgetMeter) Turns() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.turns
}

// Snapshot returns current usage as core.Resources.
func (m *BudgetMeter) Snapshot(now time.Time) core.Resources {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	elapsed := max(0, int64(now.Sub(m.startedAt)/time.Second))
	if elapsed < 0 {
		elapsed = 0
	}
	return core.Resources{
		MaxTokens:  m.exec.MaxTokens,
		MaxRuntime: m.exec.MaxRuntimeSec,
		MaxCost:    m.exec.MaxBudgetUSD,
		UsedTokens: m.used.Total(),
		UsedCost:   m.cost,
		StartedAt:  m.startedAt,
		ElapsedSec: elapsed,
	}
}

// Remaining reports remaining tokens, cost and wall time.
func (m *BudgetMeter) Remaining(now time.Time) (tokens int64, cost float64, runtime time.Duration) {
	return m.Snapshot(now).Remaining(now)
}

// Usage returns the accumulated token usage.
func (m *BudgetMeter) Usage() model.Usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.used
}

// Cost returns the accumulated spend in USD.
func (m *BudgetMeter) Cost() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cost
}
