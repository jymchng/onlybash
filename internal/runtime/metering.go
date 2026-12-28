package runtime

import (
	"context"
	"sync"
	"time"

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
// any. With a dollar budget and no price it says once that nothing is
// counted. query is what asked for a reply that is no turn of the loop, else empty.
func (e *EngineImpl) charge(cfg *Config, st *runState, modelName string, sentAt time.Time, resp *model.Response, query string) error {
	u := resp.Usage
	p := st.spending.price(cfg, modelName)
	st.spending.mu.Lock()
	st.spending.asked += max(0, e.now(cfg).Sub(sentAt))
	st.spending.mu.Unlock()
	if _, limit := st.meter.budget(); limit > 0 && !p.HasPrice() && st.spending.addUnpriced(modelName) {
		e.emit(cfg, "budget.unpriced", map[string]any{"model": modelName, "max_cost": limit})
	}
	effort, text := "", ""
	if query == "" {
		text = resp.Message.Content
		if resp.EffortRefused == nil {
			effort = taskEffort(cfg)
		}
	}
	cfg.Telemetry.Reply(telemetry.Reply{Model: modelName, Effort: effort, Usage: u, USD: model.UsageCost(u, p.At(sentAt)), Query: query, Text: text, Took: e.now(cfg).Sub(sentAt)})
	if cfg.Spent != nil {
		cfg.Spent(modelName, sentAt, u, model.UsageCost(u, p.At(sentAt)), p.HasPrice())
	}
	err := st.meter.Add(u, p.At(sentAt), e.now(cfg))
	if used, limit, news := st.meter.nearBudget(); news && err == nil {
		// For the person: nothing puts it into the conversation.
		e.emit(cfg, "budget.warning", map[string]any{"used_cost": used, "max_cost": limit, "session": st.meter.session != nil})
	}
	return err
}

// meteredComplete makes a model call that is not a turn of the loop (a
// compaction, a web_fetch answer) and charges it to the run. A budget it
// exceeds is not an error here: the reply is paid for, and the loop ends the
// run before its next request (budgetBreach).
func (e *EngineImpl) meteredComplete(ctx context.Context, cfg *Config, st *runState, req model.Request) (*model.Response, error) {
	sentAt := e.now(cfg)
	resp, err := cfg.Provider.Complete(ctx, req)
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
