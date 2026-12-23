package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// modelCatalogTTL bounds how long a provider's live model list is reused.
const modelCatalogTTL = 10 * time.Minute

// providerSet builds and caches one model.Provider per provider name, so an
// agent may run on any configured provider, not only the server default.
type providerSet struct {
	srv *Server

	mu        sync.Mutex
	providers map[string]model.Provider
	keys      map[string]string // the key each was built with
	lists     map[string]cachedList
	asking    map[string]chan struct{} // see alone
}

// alone lets one caller at a time do the slow work named what (a
// request) and returns how to end it. Hundreds of turns that start together
// do it once, and those of another provider do not wait for it: mu is only
// held for the maps. A caller whose ctx ends goes on without waiting.
func (p *providerSet) alone(ctx context.Context, what string) (end func()) {
	p.mu.Lock()
	turn := p.asking[what]
	if turn == nil {
		turn = make(chan struct{}, 1)
		p.asking[what] = turn
	}
	p.mu.Unlock()
	select {
	case turn <- struct{}{}:
		return func() { <-turn }
	case <-ctx.Done():
		return func() {}
	}
}

type cachedList struct {
	models []string
	infos  []model.ModelInfo
	err    error
	at     time.Time
}

func newProviderSet(s *Server) *providerSet {
	return &providerSet{srv: s, providers: map[string]model.Provider{}, keys: map[string]string{}, lists: map[string]cachedList{}, asking: map[string]chan struct{}{}}
}

// forAgent returns the provider an agent runs on: its own Provider when it
// names one other than the server default, else the server default.
func (p *providerSet) forAgent(name string) (model.Provider, error) {
	cfg := p.srv.Config
	if cfg == nil {
		if p.srv.Provider == nil {
			return nil, p.srv.noProvider()
		}
		return p.srv.Provider, nil
	}
	name = firstNonEmpty(name, cfg.Provider)
	pc, err := cfg.ProviderConfigFor(name, "")
	if name == cfg.Provider && pc.APIKey == cfg.APIKey {
		if p.srv.Provider == nil {
			return nil, p.srv.noProvider()
		}
		return p.srv.Provider, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w%s", err, otherProviderHint(name))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	// A key stored after the daemon started, or since the last turn, counts.
	if prov, ok := p.providers[name]; ok && p.keys[name] == pc.APIKey {
		return prov, nil
	}
	prov, err := model.NewFromConfig(pc)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w%s", name, err, otherProviderHint(name))
	}
	p.providers[name], p.keys[name] = prov, pc.APIKey
	return prov, nil
}

// otherProviderHint explains why an agent's provider, which is not the
// daemon's active one, cannot be built: the conversation was usually started
// while environment variables (ANTHROPIC_BASE_URL, ONLYBASH_API_KEY…)
// configured it, and the daemon now runs without them.
func otherProviderHint(name string) string {
	return fmt.Sprintf(" (this conversation runs on provider %q, which the daemon cannot use without the settings it was started with; "+
		"save them so every conversation can use it: onlybash config add-provider %s --api ... --base-url ..., "+
		"or check it with onlybash config check)", name, name)
}

// Catalog lists every provider with its models: the live list when the
// provider answers, else the registry's curated ids. Unconfigured hosted
// providers are listed without a fetch so the picker can say what to set.
func (p *providerSet) Catalog(ctx context.Context) api.ModelCatalog {
	cfg := p.srv.Config
	out := api.ModelCatalog{}
	if cfg == nil {
		return out
	}
	out.Provider, out.Model = cfg.Provider, cfg.Model
	names := cfg.ProviderNames()
	entries := make([]api.ProviderModels, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			entries[i] = p.entry(ctx, name)
		}(i, name)
	}
	wg.Wait()
	out.Providers = entries
	return out
}

func (p *providerSet) entry(ctx context.Context, name string) api.ProviderModels {
	cfg := p.srv.Config
	key, ps, _ := cfg.LookupProvider(name)
	e := api.ProviderModels{
		Name: key, Title: firstNonEmpty(ps.Title, key), Active: key == cfg.Provider,
		Local: ps.Local, DefaultModel: ps.Model, KeyEnv: ps.APIKeyEnv, Auth: ps.Auth,
		Configured: cfg.Configured(key),
	}
	if e.Active && cfg.Model != "" {
		e.DefaultModel = cfg.Model
	}
	if e.Configured && ps.Discover() {
		models, err := p.list(ctx, key)
		if err == nil && len(models) > 0 {
			e.Models, e.Source = models, "live"
		}
		if err != nil {
			e.Error = err.Error()
			if ps.Local {
				// A local server that does not answer is not usable now.
				e.Configured = false
			}
		}
	}
	if len(e.Models) == 0 && len(ps.Models) > 0 {
		e.Models, e.Source = append([]string(nil), ps.Models...), "settings"
	}
	if e.DefaultModel != "" && !contains(e.Models, e.DefaultModel) {
		e.Models = append([]string{e.DefaultModel}, e.Models...)
	}
	e.Models = allowedModels(cfg.Settings().AvailableModels, e.Models)
	if e.Models == nil {
		e.Models = []string{}
	}
	return e
}

// list is what the provider says it offers, asked at most once in
// modelCatalogTTL.
func (p *providerSet) list(ctx context.Context, name string) ([]string, error) {
	kept := func() (cachedList, bool) {
		p.mu.Lock()
		defer p.mu.Unlock()
		c, ok := p.lists[name]
		ttl := modelCatalogTTL
		if c.err != nil {
			ttl = 2 * time.Second // the person may have just corrected it
		}
		return c, ok && time.Since(c.at) < ttl
	}
	if c, ok := kept(); ok {
		return c.models, c.err
	}
	defer p.alone(ctx, "list "+name)()
	if c, ok := kept(); ok {
		return c.models, c.err
	}
	pc, err := p.srv.Config.ProviderConfigFor(name, "")
	if err != nil {
		return nil, err
	}
	timeout := 4 * time.Second
	if d, ok := envvar.Millis("ONLYBASH_GATEWAY_MODEL_DISCOVERY_TIMEOUT_MS"); ok && d > 0 {
		timeout = d // Claude Code's CLAUDE_CODE_GATEWAY_MODEL_DISCOVERY_TIMEOUT_MS
	}
	lctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	infos, err := model.ListModelInfo(lctx, pc)
	models := make([]string, len(infos))
	for i, m := range infos {
		models[i] = m.ID
	}
	if ctx.Err() != nil {
		return models, err // the caller gave up: that says nothing about the provider
	}
	p.mu.Lock()
	p.lists[name] = cachedList{models: models, infos: infos, err: err, at: time.Now()}
	p.mu.Unlock()
	return models, err
}

// pricing is a model's price: settings (modelPricing) first, then what the
// provider's /models list publishes. Unknown prices are zero and not Known:
// spend is not counted and the TUI shows none.
func (p *providerSet) pricing(ctx context.Context, provider, modelID string) model.Pricing {
	cfg := p.srv.Config
	if cfg == nil {
		return model.Pricing{}
	}
	if pr, ok := cfg.PricingFor(provider, modelID); ok {
		return pr
	}
	key, ps, ok := cfg.LookupProvider(firstNonEmpty(provider, cfg.Provider))
	if !ok || !ps.Discover() || !cfg.Configured(key) {
		return model.Pricing{}
	}
	if _, err := p.list(ctx, key); err != nil {
		return model.Pricing{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.lists[key].infos {
		if m.ID == modelID && m.Pricing != nil {
			return *m.Pricing
		}
	}
	return model.Pricing{}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// ifJustDone follows what a provider lacks: the daemon reads keys from the
// environment and settings only when it starts.
const ifJustDone = " · if that is done already: onlybash restart"

// noProvider is the error for a task when the configured provider could not
// be built: it names the cause, e.g. a missing key, and how to check.
func (s *Server) noProvider() error {
	if s.providerErr != nil && s.Config != nil {
		if p := s.Config.ProviderProblem(s.Config.Provider); p != "" {
			return errors.New(p + ifJustDone)
		}
	}
	if s.providerErr != nil {
		return fmt.Errorf("no model provider configured: %v (run onlybash doctor; after changing settings, onlybash restart)", s.providerErr)
	}
	return fmt.Errorf("no model provider configured")
}

// providerFor returns the provider for an agent's provider name.
func (s *Server) providerFor(name string) (model.Provider, error) {
	if s.providers == nil {
		if s.Provider == nil {
			return nil, s.noProvider()
		}
		return s.Provider, nil
	}
	return s.providers.forAgent(name)
}

// DefaultModel is the model a new agent on provider gets when it names none:
// the configured default, else the first model the provider's catalogue
// lists (the ChatGPT backend's list depends on the plan, so no fixed default
// is right for every account); "" when there is none.
func (p *providerSet) DefaultModel(ctx context.Context, provider string) string {
	id, _ := p.defaultModel(ctx, provider)
	return id
}

// defaultModel is DefaultModel; the error says why there is none.
func (p *providerSet) defaultModel(ctx context.Context, provider string) (string, error) {
	cfg := p.srv.Config
	if cfg == nil {
		return "", nil
	}
	key, ps, ok := cfg.LookupProvider(firstNonEmpty(provider, cfg.Provider))
	if !ok {
		return "", errors.New(cfg.ProviderProblem(provider))
	}
	if key == cfg.Provider && cfg.Model != "" {
		return cfg.Model, nil
	}
	if ps.Model != "" {
		return ps.Model, nil
	}
	allow := cfg.Settings().AvailableModels
	problem := cfg.ProviderProblem(key)
	if problem != "" {
		problem += ifJustDone
	} else if ps.Discover() {
		ids, err := p.list(ctx, key)
		if err != nil {
			problem = err.Error()
		} else if ids = allowedModels(allow, ids); len(ids) > 0 {
			return ids[0], nil
		}
	}
	if ids := allowedModels(allow, ps.Models); len(ids) > 0 {
		return ids[0], nil
	}
	if problem == "" {
		problem = key + " lists no models. Name one: onlybash --model ID · or for every start: onlybash config set model ID, then onlybash restart"
	}
	return "", errors.New(problem)
}

// pricingFor prices an agent's model (see providerSet.pricing).
func (s *Server) pricingFor(ctx context.Context, provider, modelID string) model.Pricing {
	if s.providers == nil {
		if s.Config == nil {
			return model.Pricing{}
		}
		pr, _ := s.Config.PricingFor(provider, modelID)
		return pr
	}
	return s.providers.pricing(ctx, provider, modelID)
}

// pricesOf is Config.PricingFor for a run on provider.
func (s *Server) pricesOf(ctx context.Context, provider string) func(string) model.Pricing {
	return func(modelID string) model.Pricing { return s.pricingFor(ctx, provider, modelID) }
}

// pricedCall makes model calls outside a run. cost is what they have cost so
// far, nil when the model's price is not known.
func (s *Server) pricedCall(ctx context.Context, p model.Provider, provider, modelID, sessionID string) (complete runtime.CompleteFunc, cost func() *float64) {
	price := s.pricingFor(ctx, provider, modelID)
	var usd float64
	spent := s.spentBy(ctx, s.latestTask(ctx, sessionID))
	complete = func(ctx context.Context, req model.Request) (*model.Response, error) {
		sentAt := time.Now()
		resp, err := p.Complete(ctx, req)
		if err == nil && resp != nil {
			c := model.UsageCost(resp.Usage, price.At(sentAt))
			usd += c
			if spent != nil {
				spent(modelID, sentAt, resp.Usage, c, price.HasPrice())
			}
		}
		return resp, err
	}
	return complete, func() *float64 {
		if !price.HasPrice() {
			return nil
		}
		return &usd
	}
}

// allowedModels keeps the models settings' availableModels allows (Claude
// Code's key); an empty allow list keeps all. Entries match a model id
// exactly or as a prefix ending in "*".
func allowedModels(allow, models []string) []string {
	if len(allow) == 0 {
		return models
	}
	out := []string{}
	for _, m := range models {
		for _, a := range allow {
			if a == m || (strings.HasSuffix(a, "*") && strings.HasPrefix(m, strings.TrimSuffix(a, "*"))) {
				out = append(out, m)
				break
			}
		}
	}
	return out
}
