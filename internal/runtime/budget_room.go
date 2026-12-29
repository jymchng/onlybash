package runtime

import (
	"context"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// Several agents that spend from one budget each had a request under way when
// it was used up, and all of those are billed. So a request begins only while
// those under way are expected to leave something of the budget: near its end
// the agents ask one after another, and one request at most goes beyond it.

// roomPatience is the longest that a request waits for others. One of them can
// itself be waiting for a provider that answers nobody.
const roomPatience = 2 * time.Minute

// room is what the requests under way are expected to cost.
type room struct {
	usd   float64
	n     int
	left  int           // how many have ended
	freed chan struct{} // closed when one of them ends
}

// enter waits until the budgets of m, and those it works within, have room for
// a request that is expected to cost usd. leave says that it is counted.
func (m *BudgetMeter) enter(ctx context.Context, usd float64, patience time.Duration) (leave func(), err error) {
	var in []*BudgetMeter
	leave = func() {
		for _, m := range in {
			m.mu.Lock()
			if m.room.usd, m.room.n, m.room.left = m.room.usd-usd, m.room.n-1, m.room.left+1; m.room.n == 0 {
				m.room.usd = 0 // not what is left of sums and differences
			}
			if m.room.freed != nil {
				close(m.room.freed)
				m.room.freed = nil
			}
			m.mu.Unlock()
		}
		in = nil
	}
	late := time.NewTimer(patience)
	defer late.Stop()
	gaveUp := false
	for ; m != nil; m = m.within {
		if _, limit := m.budget(); limit <= 0 {
			continue
		}
		for {
			m.mu.Lock()
			left := m.room.left
			m.mu.Unlock()
			used, limit := m.spent()
			if used > limit {
				leave()
				return nil, errs.Errorf("%w: %s", ErrBudgetExceeded, m.usedUp(used, limit))
			}
			m.mu.Lock()
			if left != m.room.left { // what that one cost may be in neither
				m.mu.Unlock()
				continue
			}
			if m.room.n == 0 || gaveUp || used+m.room.usd < limit {
				m.room.usd, m.room.n = m.room.usd+usd, m.room.n+1
				in = append(in, m)
				m.mu.Unlock()
				break
			}
			if m.room.freed == nil {
				m.room.freed = make(chan struct{})
			}
			freed := m.room.freed
			m.mu.Unlock()
			select {
			case <-freed:
			case <-late.C:
				gaveUp = true
			case <-ctx.Done():
				leave()
				return nil, context.Cause(ctx)
			}
		}
	}
	return leave, nil
}

// enterBudget is enter for a request of a run. expected is what it may cost, 0
// when that is only known from its size.
func (e *EngineImpl) enterBudget(ctx context.Context, cfg *Config, st *runState, req *model.Request, expected float64) (func(), error) {
	m := st.meter
	if _, limit := m.budget(); limit <= 0 && m.within == nil {
		m = scriptOf(ctx).room // an agent of a workflow has neither
	}
	if m == nil {
		return func() {}, nil
	}
	if expected == 0 {
		expected = model.UsageCost(model.Usage{InputTokens: int64(EstimateTokens(requestSize(req)))}, st.spending.price(cfg, req.Model).At(e.now(cfg)))
	}
	return m.enter(ctx, expected, roomPatience)
}

func requestSize(req *model.Request) int {
	n := len(req.System)
	for i := range req.Messages {
		m := &req.Messages[i]
		n += len(m.Content) + len(m.Reminder)
		for _, c := range m.ToolCalls {
			n += len(c.Name) + len(c.Arguments)
		}
	}
	for i := range req.Tools {
		n += len(req.Tools[i].Description) + 200 // about, for its parameters
	}
	return n
}
