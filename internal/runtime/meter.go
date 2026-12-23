package runtime

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// BudgetMeter is the default Meter. It tracks tokens, spend, turns and wall
// time against an ExecutionConfig and is safe for concurrent use.
type BudgetMeter struct {
	mu        sync.Mutex
	exec      core.ExecutionConfig
	startedAt time.Time
	used      model.Usage
	cost      float64
	turns     int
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
	m.cost += model.UsageCost(u, pricing)
	tokens := m.used.Total()
	cost := m.cost
	m.mu.Unlock()

	var breaches []string
	if m.exec.MaxTokens > 0 && tokens > m.exec.MaxTokens {
		breaches = append(breaches, fmt.Sprintf("tokens %d/%d", tokens, m.exec.MaxTokens))
	}
	if m.exec.MaxBudgetUSD > 0 && cost > m.exec.MaxBudgetUSD {
		breaches = append(breaches, fmt.Sprintf("cost $%.4f/$%.4f", cost, m.exec.MaxBudgetUSD))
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
	return fmt.Errorf("%w: %s", ErrBudgetExceeded, strings.Join(breaches, ", "))
}

// ReserveTurn increments the turn counter and returns ErrMaxTurns when the
// configured turn limit would be exceeded.
func (m *BudgetMeter) ReserveTurn() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.turns + 1
	if m.exec.MaxTurns > 0 && next > m.exec.MaxTurns {
		return fmt.Errorf("%w: %d/%d", ErrMaxTurns, m.turns, m.exec.MaxTurns)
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
