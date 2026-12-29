package runtime

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// Many agents ask the model at once, and what their replies cost is known only
// when they are there: a budget of a dollar ended at $1.18. So near its end a
// budget lets no more requests go than fit, by what they are expected to cost.
// The others wait for a reply and look again. A request that waits for nobody
// always goes: no run ends earlier than it did.

// flightPatience is how long the others wait while nothing moves: the requests
// under way can be waiting themselves, for a provider that is silent. Then one
// more goes, and one after each such time.
const flightPatience = 2 * time.Minute

// flights are the requests under way that a budget pays.
type flights struct {
	mu      sync.Mutex
	usd     float64 // what they are expected to cost
	n       int
	replies [8]float64 // what the last ones cost
	seen    int
	landed  chan struct{} // closed when one is over
	moved   time.Time     // when one last began or was over
}

// payers are the budgets with a limit that pay for a request of the run, its
// own first. The agents of a workflow are paid by the run that started it.
func (m *BudgetMeter) payers() (all []*BudgetMeter) {
	for ; m != nil; m = m.above() {
		if _, limit := m.budget(); limit > 0 {
			all = append(all, m)
		}
	}
	return all
}

func (m *BudgetMeter) above() *BudgetMeter {
	if m.within != nil {
		return m.within
	}
	return m.script
}

// dearest is what the dearest of the last replies cost, 0 for none yet. Not the
// average: an agent's first reply is short, its last one long.
func (f *flights) dearest() float64 { return slices.Max(f.replies[:]) }

func (f *flights) replied(usd float64) {
	f.mu.Lock()
	f.replies[f.seen%len(f.replies)] = usd
	f.seen++
	f.mu.Unlock()
}

// admit waits until each budget that pays has room for a request. It is
// expected to cost what the run's reply before it did (last), or the dearest of
// the budgets' last replies; before the first of all, most, what its longest
// reply would.
// landed is to be called when the reply is counted, or there is none.
func (m *BudgetMeter) admit(ctx context.Context, last, most float64) (landed func()) {
	payers := m.payers()
	if len(payers) == 0 || most <= 0 {
		return func() {}
	}
	for {
		wait, left, usd := tryAll(payers, last, most)
		if wait == nil {
			var once sync.Once
			return func() { once.Do(func() { land(payers, usd) }) }
		}
		late := time.NewTimer(left)
		select {
		case <-wait:
			late.Stop()
		case <-late.C:
		case <-ctx.Done():
			late.Stop()
			return func() {}
		}
	}
}

// tryAll takes the room, or returns what to wait for, and for how long at most.
// The locks are taken from the run up, by everybody.
func tryAll(payers []*BudgetMeter, last, most float64) (wait <-chan struct{}, left time.Duration, usd float64) {
	for _, p := range payers {
		p.flights.mu.Lock()
		defer p.flights.mu.Unlock()
	}
	usd = last
	for _, p := range payers {
		usd = max(usd, p.flights.dearest())
	}
	if usd == 0 {
		usd = most
	}
	for _, p := range payers {
		f := &p.flights
		used, limit := p.spent()
		left := flightPatience - time.Since(f.moved)
		if f.n > 0 && left > 0 && used < limit && used+f.usd+usd > limit {
			if f.landed == nil {
				f.landed = make(chan struct{})
			}
			return f.landed, left, 0
		}
	}
	for _, p := range payers {
		p.flights.n++
		p.flights.usd += usd
		p.flights.moved = time.Now()
	}
	return nil, 0, usd
}

func land(payers []*BudgetMeter, usd float64) {
	for _, p := range payers {
		f := &p.flights
		f.mu.Lock()
		if f.n--; f.n == 0 {
			f.usd = 0
		} else {
			f.usd = max(0, f.usd-usd)
		}
		f.moved = time.Now()
		if f.landed != nil {
			close(f.landed)
			f.landed = nil
		}
		f.mu.Unlock()
	}
}

// admit is BudgetMeter.admit for the request that the run is about to send. An
// error is the end of its budget, which others may have used up meanwhile.
func (e *EngineImpl) admit(ctx context.Context, st *runState, req *model.Request) error {
	st.land()
	p := st.spending.price(st.cfg, req.Model).At(e.now(st.cfg))
	input := st.contextTokens
	if st.lastReply == 0 { // only the conversation is counted so far
		tools, _ := st.tools.schemaBytes()
		input += EstimateTokens(len(req.System) + tools)
	}
	most := model.UsageCost(model.Usage{InputTokens: int64(input), OutputTokens: int64(req.MaxTokens)}, p)
	st.landed = st.meter.admit(ctx, st.lastReply, most)
	err := ctx.Err() // the budget ended the run while it waited, or somebody did
	if err == nil {
		err = budgetBreach(st.meter, e.now(st.cfg))
	}
	if err != nil {
		st.land()
	}
	return err
}

// land says that the run's request is over and counted.
func (st *runState) land() {
	if st.landed != nil {
		st.landed()
		st.landed = nil
	}
}

// admitAside is admit for a request that is no turn of the loop: a compaction,
// or the answer about a page. A budget that is used up is no error here
// (meteredComplete). It has a flight of its own, for tools run side by side.
func (e *EngineImpl) admitAside(ctx context.Context, cfg *Config, st *runState, req *model.Request) (landed func()) {
	size := len(req.System)
	for i := range req.Messages {
		size += len(req.Messages[i].Content) + len(req.Messages[i].Reminder)
	}
	usd := model.UsageCost(model.Usage{InputTokens: int64(EstimateTokens(size))}, st.spending.price(cfg, req.Model).At(e.now(cfg)))
	return st.meter.admit(ctx, usd, usd)
}
