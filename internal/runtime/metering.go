package runtime

import (
	"cmp"
	"context"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/telemetry"
)

// CompleteFunc performs one model call. Compact and CheckGoal take one, so
// that whoever calls them decides how it is paid for.
type CompleteFunc func(ctx context.Context, req model.Request) (*model.Response, error)

// spending prices the replies of one run by the model that wrote them. It is
// safe for concurrent use: read-only tools run side by side.
type spending struct {
	mu sync.Mutex
	// prices are looked up once per run and model.
	prices map[string]model.Pricing
	// unpriced are the models that replied without a known price.
	unpriced map[string]bool
	// asked is how long the replies took, with the waits of retries.
	asked time.Duration
}

func (s *spending) waited() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked
}

// price is modelName's price in this run.
func (s *spending) price(cfg *Config, modelName string) model.Pricing {
	if cfg.PricingFor == nil {
		return cfg.Pricing
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.prices[modelName]
	if !ok {
		if s.prices == nil {
			s.prices = map[string]model.Pricing{}
		}
		p = cfg.PricingFor(modelName)
		s.prices[modelName] = p
	}
	return p
}

// addUnpriced records a model without a price; true the first time.
func (s *spending) addUnpriced(modelName string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unpriced[modelName] {
		return false
	}
	if s.unpriced == nil {
		s.unpriced = map[string]bool{}
	}
	s.unpriced[modelName] = true
	return true
}

func (s *spending) anyUnpriced() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.unpriced) > 0
}

// charge adds a reply's usage to the run's meter at the price modelName had
// when the request was sent, and returns the budget breach that causes, if
// any. query is what asked for a reply that is no turn of the loop, else empty.
func (e *EngineImpl) charge(cfg *Config, st *runState, modelName string, sentAt time.Time, resp *model.Response, query string) error {
	st.spending.mu.Lock()
	st.spending.asked += max(0, e.now(cfg).Sub(sentAt))
	st.spending.mu.Unlock()
	effort, text := "", ""
	if query == "" {
		text = resp.Message.Content
		if effort = taskEffort(cfg); resp.EffortRefused != nil {
			effort = resp.EffortRefused.Used
		}
	}
	return e.count(cfg, st, sentAt, telemetry.Reply{Model: modelName, Effort: effort, Usage: resp.Usage, Query: query, Text: text, Took: e.now(cfg).Sub(sentAt)})
}

// count adds what a reply used to every sum there is: telemetry, what was
// spent, the run's meter and the budgets it works within.
func (e *EngineImpl) count(cfg *Config, st *runState, sentAt time.Time, r telemetry.Reply) error {
	p := st.spending.price(cfg, r.Model)
	r.USD = model.UsageCost(r.Usage, p.At(sentAt))
	if !p.HasPrice() {
		for m := st.meter; m != nil; m = m.within {
			if m.unpriced != nil {
				m.unpriced(r.Model)
			}
		}
	}
	cfg.Telemetry.Reply(r)
	if cfg.Spent != nil {
		cfg.Spent(r.Model, sentAt, r.Usage, r.USD, p.HasPrice())
	}
	if r.Query == "" && !r.Lost && r.USD > 0 {
		st.lastReply = r.USD
		for _, m := range st.meter.payers() {
			m.flights.replied(r.USD)
		}
	}
	err := st.meter.Add(r.Usage, p.At(sentAt), e.now(cfg))
	if err == nil {
		st.meter.warn(st.meter.budget())
		st.meter.warnLimits(e.now(cfg))
	} else if used, limit := st.meter.budget(); limit > 0 && used > limit {
		st.meter.endAgents(st.meter.usedUp(used, limit))
	}
	if above := st.meter.within.addAgent(r.USD); err == nil {
		err = above
	}
	return err
}

// unpriced says once, with a dollar budget, that a model's replies are not
// measured.
func (e *EngineImpl) unpriced(cfg *Config, st *runState, modelName string) {
	if _, limit := st.meter.budget(); limit > 0 && st.spending.addUnpriced(modelName) {
		e.emit(cfg, "budget.unpriced", map[string]any{"model": modelName, "max_cost": limit})
	}
}

// countLost counts the answers to a request that did not come to their end:
// the provider bills them. A budget that this exceeds ends the run before its
// next request, as with meteredComplete.
func (e *EngineImpl) countLost(ctx context.Context, cfg *Config, st *runState, modelName, query string, sentAt time.Time) context.Context {
	return model.WithLostUsage(ctx, func(u model.Usage) {
		_ = e.count(cfg, st, sentAt, telemetry.Reply{Model: modelName, Usage: u, Query: query, Lost: true})
	})
}

// meteredComplete makes a model call that is not a turn of the loop (a
// compaction, a web_fetch answer) and charges it to the run. A budget it
// exceeds is not an error here: the reply is paid for, and the loop ends the
// run before its next request (budgetBreach).
func (e *EngineImpl) meteredComplete(ctx context.Context, cfg *Config, st *runState, req model.Request) (*model.Response, error) {
	config.LimitEffort(&req, effortLimit(cfg, cmp.Or(req.Model, agentModel(cfg))))
	defer e.admitAside(ctx, cfg, st, &req)()
	sentAt := e.now(cfg)
	resp, err := cfg.Provider.Complete(e.countLost(ctx, cfg, st, req.Model, telemetry.MadeFor(ctx), sentAt), req)
	if err == nil && resp != nil {
		_ = e.charge(cfg, st, req.Model, sentAt, resp, telemetry.MadeFor(ctx))
	} else if ctx.Err() == nil {
		cfg.Telemetry.RequestFailed(req.Model, "", telemetry.MadeFor(ctx), err, e.now(cfg).Sub(sentAt))
	}
	return resp, err
}

// spendUnmeasured reports whether a dollar budget cannot be measured: the
// run's model has no price, or a model that already replied had none.
func (st *runState) spendUnmeasured(cfg *Config) bool {
	return st.exec.MaxBudgetUSD > 0 && (st.spending.anyUnpriced() || !st.spending.price(cfg, agentModel(cfg)).HasPrice())
}
