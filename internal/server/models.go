package server

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/telemetry"
)

// modelCatalogTTL bounds how long a provider's live model list is reused.
const modelCatalogTTL = 10 * time.Minute

// providerSet builds and caches one model.Provider per provider name, so an
// agent may run on any configured provider, not only the server default. It
// follows the settings files (config.Live): a turn that has its provider
// keeps it, the next one gets what the files say then.
type providerSet struct {
	srv  *Server
	live *config.Live

	mu        sync.Mutex
	providers map[string]builtProvider
	lists     map[string]cachedList
	asking    map[string]chan struct{} // see alone
	local     localLook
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

type builtProvider struct {
	model.Provider
	from model.ProviderConfig
}

type cachedList struct {
	from   model.ProviderConfig
	models []string
	infos  []model.ModelInfo
	err    error
	at     time.Time
}

func newProviderSet(s *Server) *providerSet {
	return &providerSet{srv: s, live: config.NewLive(s.Config), providers: map[string]builtProvider{}, lists: map[string]cachedList{}, asking: map[string]chan struct{}{}}
}

// config is the configuration with the providers the settings files define
// now; nil on a server without one.
//
//go:noinline
func (p *providerSet) config() *config.Config {
	cfg, _ := p.live.Config()
	return cfg
}

// sameProvider reports whether a client built from a serves b.
//
//go:noinline
func sameProvider(a, b model.ProviderConfig) bool {
	a.KeySource, b.KeySource = "", ""
	a.TokenSource, b.TokenSource = nil, nil // it reads the credential store on each use
	return reflect.DeepEqual(a, b)
}

// startedWith is what the server's own provider was built from.
func (s *Server) startedWith() model.ProviderConfig {
	pc := s.Config.ProviderConfig()
	pc.APIKey = s.Config.APIKey
	return pc
}

// settings is the server's configuration with the providers as the settings
// files define them now.
//
//go:noinline
func (s *Server) settings() *config.Config {
	if s.providers == nil {
		return s.Config
	}
	return s.providers.config()
}

// forAgent returns the provider an agent runs on: its own Provider when it
// names one other than the server default, else the server default.
func (p *providerSet) forAgent(name string) (model.Provider, error) {
	cfg, unread := p.live.Config()
	if cfg == nil {
		if p.srv.Provider == nil {
			return nil, p.srv.noProvider()
		}
		return p.srv.Provider, nil
	}
	name = firstNonEmpty(name, cfg.Provider)
	key, _, ok := cfg.LookupProvider(name)
	if !ok && unread != nil {
		return nil, errs.Errorf("provider %s is not known, and the settings cannot be read: %w", auth.Shown(name), unread)
	}
	if !ok {
		return nil, errors.New(config.NotDefined(name))
	}
	pc, err := cfg.ProviderConfigFor(key, "")
	if err != nil {
		return nil, err
	}
	if key == p.srv.Config.Provider && p.srv.Provider != nil && sameProvider(p.srv.startedWith(), pc) {
		return p.srv.Provider, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if b, ok := p.providers[key]; ok && sameProvider(b.from, pc) {
		return b.Provider, nil
	}
	prov, err := model.NewFromConfig(pc)
	if err != nil {
		if problem := cfg.ProviderProblem(key); problem != "" {
			return nil, errors.New(problem + ifSetSince(cfg, key))
		}
		return nil, errs.Errorf("provider %s: %w (to check the settings: onlybash config check)", key, err)
	}
	p.providers[key] = builtProvider{prov, pc}
	return prov, nil
}

// Catalog lists every provider with its models: the live list when the
// provider answers, else the registry's curated ids. Unconfigured hosted
// providers are listed without a fetch so the picker can say what to set.
// Servers on this computer that nobody set up are looked for on the side:
// detect (api.DetectNow, api.DetectOff or "") says whether, and what is known
// by then is in the answer.
func (p *providerSet) Catalog(ctx context.Context, detect string) api.ModelCatalog {
	cfg := p.config()
	out := api.ModelCatalog{}
	if cfg == nil {
		return out
	}
	out.Provider, out.Model = cfg.Provider, cfg.Model
	on := cfg.Settings().LocalModelDetection
	look := detect != api.DetectOff && (on == nil || *on)
	if look {
		p.lookLocal(cfg, detect == api.DetectNow)
	}
	names := cfg.ProviderNames()
	entries := make([]api.ProviderModels, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			entries[i] = p.entry(ctx, cfg, name)
		}(i, name)
	}
	wg.Wait()
	if look {
		out.Detecting = p.addLocal(cfg, entries)
	}
	out.Providers = entries
	return out
}

func (p *providerSet) entry(ctx context.Context, cfg *config.Config, name string) api.ProviderModels {
	key, ps, _ := cfg.LookupProvider(name)
	e := api.ProviderModels{
		Name: key, Title: firstNonEmpty(ps.Title, key), Active: key == cfg.Provider,
		Local: ps.Local, DefaultModel: ps.Model, KeyEnv: ps.APIKeyEnv, Auth: ps.Auth,
		Configured: cfg.Configured(key), Start: ps.Start,
	}
	if e.Active && cfg.Model != "" {
		e.DefaultModel = cfg.Model
	}
	found := !e.Active && ps.LooksFor() // by lookLocal
	if e.Configured && ps.Discover() && !found {
		pc, err := cfg.ProviderConfigFor(key, "")
		if err == nil {
			var models []string
			if models, err = p.list(ctx, key, pc); err == nil && len(models) > 0 {
				e.Models, e.Source = models, "live"
			}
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
	alias := model.AliasFamily(e.DefaultModel, false) != "" || strings.EqualFold(e.DefaultModel, defaultAlias)
	if e.DefaultModel != "" && !contains(e.Models, e.DefaultModel) && (!alias || len(e.Models) == 0) {
		e.Models = append([]string{e.DefaultModel}, e.Models...)
	}
	if found {
		e.Configured = len(e.Models) > 0 // named in the settings
	}
	if pc, err := cfg.ProviderConfigFor(key, ""); err == nil {
		e.NoVision = model.RefusedImages(pc)
		p.mu.Lock()
		infos := p.lists[key].infos
		p.mu.Unlock()
		for _, m := range infos {
			if m.NoVision && !slices.Contains(e.NoVision, m.ID) {
				e.NoVision = append(e.NoVision, m.ID)
			}
			if m.NoTools {
				e.NoTools = append(e.NoTools, m.ID)
			}
		}
	}
	e.Models = cfg.Settings().AllowedModels(e.Models)
	if e.Models == nil {
		e.Models = []string{}
	}
	return e
}

// list is what the provider says it offers, asked at most once in
// modelCatalogTTL.
func (p *providerSet) list(ctx context.Context, name string, pc model.ProviderConfig) ([]string, error) {
	kept := func() (cachedList, bool) {
		p.mu.Lock()
		defer p.mu.Unlock()
		c, ok := p.lists[name]
		ttl := modelCatalogTTL
		if c.err != nil {
			ttl = 2 * time.Second // the person may have just corrected it
		}
		return c, ok && time.Since(c.at) < ttl && sameProvider(c.from, pc)
	}
	if c, ok := kept(); ok {
		return c.models, c.err
	}
	defer p.alone(ctx, "list "+name)()
	if c, ok := kept(); ok {
		return c.models, c.err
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
	p.lists[name] = cachedList{from: pc, models: models, infos: infos, err: err, at: time.Now()}
	p.mu.Unlock()
	return models, err
}

// pricing is a model's price: settings (modelPricing) first, then what the
// provider's /models list publishes. Unknown prices are zero and not Known:
// spend is not counted and the TUI shows none.
func (p *providerSet) pricing(ctx context.Context, provider, modelID string) model.Pricing {
	cfg := p.config()
	if cfg == nil {
		return model.Pricing{}
	}
	if pr, ok := cfg.PricingFor(provider, modelID); ok {
		return pr
	}
	if m := p.info(ctx, cfg, provider, modelID); m.Pricing != nil {
		return *m.Pricing
	}
	return model.Pricing{}
}

// info is what the provider's list says about a model, empty when it says
// nothing. A name without a date is also the dated model.
func (p *providerSet) info(ctx context.Context, cfg *config.Config, provider, modelID string) (found model.ModelInfo) {
	key, ps, ok := cfg.LookupProvider(firstNonEmpty(provider, cfg.Provider))
	if !ok || !ps.Discover() || !cfg.Configured(key) {
		return found
	}
	pc, err := cfg.ProviderConfigFor(key, "")
	if err != nil {
		return found
	}
	if _, err := p.list(ctx, key, pc); err != nil {
		return found
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.lists[key].infos {
		if m.ID == modelID {
			return m
		}
		if date, ok := strings.CutPrefix(m.ID, modelID+"-20"); ok && len(date) == 6 && strings.Trim(date, "0123456789") == "" {
			found = m
		}
	}
	return found
}

//go:noinline
func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// ifSetSince follows what a provider lacks: a running server has the
// variables it started with. Settings and stored keys it reads for each turn.
func ifSetSince(cfg *config.Config, name string) string {
	if _, ps, ok := cfg.LookupProvider(name); !ok || len(ps.APIKeyEnv) == 0 {
		return ""
	}
	return " · if the variable is set already: onlybash restart"
}

// noProvider is the error for a task when the configured provider could not
// be built: it names the cause, e.g. a missing key, and how to check.
func (s *Server) noProvider() error {
	if s.providerErr != nil && s.Config != nil {
		if p := s.Config.ProviderProblem(s.Config.Provider); p != "" {
			return errors.New(p + ifSetSince(s.Config, s.Config.Provider))
		}
	}
	if s.providerErr != nil {
		return errs.Errorf("no model provider configured: %v (run onlybash doctor; after changing settings, onlybash restart)", s.providerErr)
	}
	return errs.Errorf("no model provider configured")
}

// cannotRun says why this server cannot run a turn on its default provider,
// or "".
func (s *Server) cannotRun() string {
	if s.executor == nil {
		return "it runs no turns"
	}
	if _, err := s.providerFor(""); err != nil {
		return err.Error()
	}
	return ""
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
// the configured default, else the first model of the provider's catalogue that
// can hold a conversation (the ChatGPT backend's list depends on the plan, so
// no fixed default is right for every account); "" when there is none.
//
//go:noinline
func (p *providerSet) DefaultModel(ctx context.Context, provider string) string {
	id, _ := p.defaultModel(ctx, provider)
	return id
}

// defaultModel is DefaultModel; the error says why there is none.
func (p *providerSet) defaultModel(ctx context.Context, provider string) (string, error) {
	if cfg := p.config(); cfg != nil {
		return p.defaultModelIn(ctx, provider, cfg.Settings())
	}
	return "", nil
}

// defaultModelIn is defaultModel among the models st lets through.
func (p *providerSet) defaultModelIn(ctx context.Context, provider string, st *config.Settings) (string, error) {
	cfg := p.config()
	if cfg == nil {
		return "", nil
	}
	provider = firstNonEmpty(provider, cfg.Provider)
	key, ps, ok := cfg.LookupProvider(provider)
	if !ok {
		return "", errors.New(cfg.ProviderProblem(provider))
	}
	allowed := func(id string) bool {
		return id != "" && !strings.EqualFold(id, defaultAlias) && len(st.AllowedModels([]string{p.unaliased(ctx, cfg, provider, id, false)})) > 0
	}
	if key == cfg.Provider && allowed(cfg.Model) {
		return cfg.Model, nil
	}
	if allowed(ps.Model) {
		return ps.Model, nil
	}
	problem := cfg.ProviderProblem(key)
	if problem != "" {
		problem += ifSetSince(cfg, key)
	} else if ps.Discover() {
		pc, err := cfg.ProviderConfigFor(key, "")
		var ids []string
		if err == nil {
			ids, err = p.list(ctx, key, pc)
		}
		if err != nil {
			problem = err.Error()
		} else if ids = st.AllowedModels(ids); len(ids) > 0 {
			return ids[max(0, slices.IndexFunc(ids, model.Converses))], nil
		}
	}
	if ids := st.AllowedModels(ps.Models); len(ids) > 0 {
		return ids[0], nil
	}
	if problem == "" {
		problem = key + " lists no models. Name one: onlybash --model ID · or for every start: onlybash config set model ID"
	}
	return "", errors.New(problem)
}

// contextWindow is a model's context window in tokens, as the provider's list
// has it; 0 when it does not say.
func (p *providerSet) contextWindow(ctx context.Context, provider, modelID string) int {
	if p == nil {
		return 0
	}
	cfg := p.config()
	if cfg == nil {
		return 0
	}
	return config.KnownWindow(p.info(ctx, cfg, provider, modelID).ContextLength)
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
	last := s.latestTask(ctx, sessionID)
	conversation := sessionID
	if last != nil {
		conversation = s.executor.conversation(ctx, last, &core.Session{ID: sessionID})
	}
	spent, counted := s.spentBy(last, nil, provider, conversation, sessionID), s.outside(sessionID, last)
	var sources []string
	if last != nil {
		sources = ruleSources(last)
	}
	most := config.EffortCap(settingsDir(last), sources, taskFlag(last))(modelID)
	complete = func(ctx context.Context, req model.Request) (*model.Response, error) {
		config.LimitEffort(&req, most)
		sentAt := time.Now()
		count := func(r telemetry.Reply) {
			r.Model, r.Query, r.USD = modelID, telemetry.MadeFor(ctx), model.UsageCost(r.Usage, price.At(sentAt))
			usd += r.USD
			spent(modelID, sentAt, r.Usage, r.USD, price.HasPrice())
			counted.Reply(r)
		}
		resp, err := p.Complete(model.WithLostUsage(ctx, func(u model.Usage) { count(telemetry.Reply{Usage: u, Lost: true}) }), req)
		if err == nil && resp != nil {
			count(telemetry.Reply{Usage: resp.Usage, Took: time.Since(sentAt)})
		} else if ctx.Err() == nil {
			counted.RequestFailed(modelID, "", telemetry.MadeFor(ctx), err, time.Since(sentAt))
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

// defaultAlias stands for the model of a new conversation.
const defaultAlias = "default"

// unaliased is the model that an alias (opus, best, opusplan) stands for: the
// newest of its family that provider lists. Anything else, and an alias for
// which the provider lists none, comes back as it is.
func (p *providerSet) unaliased(ctx context.Context, cfg *config.Config, provider, name string, plan bool) string {
	family := model.AliasFamily(name, plan)
	if family == "" {
		return name
	}
	for _, want := range []string{name, family} { // a model may be called best
		if id := p.offered(ctx, cfg, provider, want); id != "" {
			return id
		}
	}
	return name
}

// runModel is the model to ask when name is chosen on provider: the default
// without a name, and what an alias stands for. plan is another one for plan
// mode, or "".
func (s *Server) runModel(ctx context.Context, provider, name string, st *config.Settings) (id, plan string) {
	cfg := s.settings()
	if s.providers == nil || cfg == nil {
		return name, ""
	}
	if st == nil {
		st = cfg.Settings()
	}
	if name == "" || strings.EqualFold(name, defaultAlias) {
		name, _ = s.providers.defaultModelIn(ctx, provider, st)
	}
	id = s.providers.unaliased(ctx, cfg, provider, name, false)
	if strings.EqualFold(name, model.PlanAlias) && id != name {
		if to := s.providers.unaliased(ctx, cfg, provider, name, true); to != id && len(st.AllowedModels([]string{to})) > 0 && !strings.EqualFold(to, name) {
			plan = to
		}
	}
	return id, plan
}

// allowedModel puts a model that the settings allow in the place of one they
// do not (availableModels, deniedModels), as Claude Code does, and says so. The
// conversation keeps it, so that it is said once.
func (e *Executor) allowedModel(ctx context.Context, task *core.Task, session *core.Session, agent *core.Agent, depth int) (*core.Agent, error) {
	st, err := config.ModelSettings(settingsDir(task), taskFlag(task))
	if err != nil || agent.Model == "" || len(st.AllowedModels([]string{agent.Model})) > 0 {
		return agent, nil // settings that cannot be read stop the turn elsewhere
	}
	to := ""
	if e.srv.providers != nil {
		to, _ = e.srv.providers.defaultModelIn(ctx, agent.Provider, st)
	}
	for _, id := range st.AllowedModels(st.AvailableModels) {
		if to == "" && !strings.HasSuffix(id, "*") && strings.ContainsAny(id, "-./") { // a model, not a family
			to = id
		}
	}
	if to == "" {
		return nil, errs.Errorf("the settings do not allow the model %s (availableModels, deniedModels), and name no other. Choose one with --model or /model", agent.Model)
	}
	e.recordEvent(ctx, task, session, core.Event{Type: "model.fallback", Data: map[string]any{"from": agent.Model, "to": to, "restricted": true}})
	if depth == 0 && task.Metadata[metaPhaseModel] == "" { // a phase's model is not the conversation's
		session.Model = to
		e.changeSession(ctx, session.ID, func(s *core.Session) { s.Model = to })
	}
	a := *agent
	a.Model = to
	return &a, nil
}

// skillModel puts the model of a skill that a person started as /name in the
// place of the conversation's, for this turn. One that cannot be used changes
// nothing, and that is said. A project's skill cannot send the conversation to
// another provider.
func (e *Executor) skillModel(ctx context.Context, task *core.Task, session *core.Session, agent *core.Agent, list []skills.Skill) *core.Agent {
	var sk skills.Skill
	typed, _ := skills.Typed(list, task.Input, task.Metadata)
	for i := range typed { // of several the last that names one, as for the effort
		if i == 0 || typed[i].Model != "" {
			sk = typed[i]
		}
	}
	ok := len(typed) > 0
	if name := task.Metadata[forkedSkillKey]; name != "" {
		sk, ok = skills.Find(list, name)
	} else if sk.Fork {
		return agent // its subagent's
	}
	if !ok || sk.Model == "" || e.srv.providers == nil {
		return agent
	}
	cfg := e.srv.settings()
	st, err := config.ModelSettings(settingsDir(task), taskFlag(task))
	if cfg == nil || err != nil {
		return agent
	}
	a := *agent
	a.Model = e.srv.providers.offered(ctx, cfg, agent.Provider, sk.Model)
	why := ""
	if a.Model == "" {
		a.Model, a.Provider, why = namedModel(cfg, st, sk.Model, sk.Scope == skills.ScopeUser || sk.Scope == skills.ScopeManaged, agent.Provider)
	}
	switch {
	case why == noSuchModel:
		why = "is not in the /model list of this provider and has no entry in the setting agentModels"
	case why == "" && len(st.AllowedModels([]string{a.Model})) == 0:
		why = "is not allowed by the settings (availableModels, deniedModels)"
	case why == "" && a.Model == agent.Model && a.Provider == agent.Provider:
		return agent
	}
	data := map[string]any{"skill": sk.Name, "asked": sk.Model, "model": a.Model}
	if why != "" {
		data["model"], data["problem"] = agent.Model, why
	}
	e.recordEvent(ctx, task, session, core.Event{Type: "skill.model", Data: data})
	if why != "" {
		return agent
	}
	return &a
}

// familyModel is the model that ANTHROPIC_DEFAULT_HAIKU_MODEL and its like
// name for a Claude family, "" without one. As ANTHROPIC_MODEL, they are about
// the anthropic provider and the clouds that host its models.
func familyModel(cfg *config.Config, provider, want string) string {
	family := strings.ToUpper(want)
	if !slices.Contains([]string{"HAIKU", "SONNET", "OPUS", "FABLE"}, family) {
		return ""
	}
	if key, ps, _ := cfg.LookupProvider(firstNonEmpty(provider, cfg.Provider)); key != "anthropic" && !ps.InCloud() {
		return ""
	}
	return envvar.Get("ANTHROPIC_DEFAULT_" + family + "_MODEL")
}

// offered finds a model that a person could choose in /model for provider: its
// id, or for a Claude family ("haiku") the newest of it. "" when there is none.
func (p *providerSet) offered(ctx context.Context, cfg *config.Config, provider, want string) string {
	if to := familyModel(cfg, provider, want); to != "" {
		return to
	}
	found, newest := "", 0
	for _, id := range p.entry(ctx, cfg, firstNonEmpty(provider, cfg.Provider)).Models {
		if id == want {
			return id
		}
		if family, version := model.ClaudeVersion(id); family != "" && version > newest && strings.EqualFold(family, want) {
			found, newest = id, version
		}
	}
	return found
}
