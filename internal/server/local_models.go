package server

import (
	"context"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

// localLookTTL is how long what a look at this computer found is kept.
const localLookTTL = 3 * time.Minute

// localLook is what the last look for model servers on this computer found, by
// base URL. providerSet.mu guards it.
type localLook struct {
	at    time.Time
	busy  bool
	found map[string]model.Local
}

// lookLocal looks for the model servers on this computer, all at once and in
// the background, unless a look is under way or, without now, the last one is
// recent enough.
func (p *providerSet) lookLocal(cfg *config.Config, now bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.local.busy {
		return
	}
	stale := now || time.Since(p.local.at) >= localLookTTL
	found := map[string]model.Local{}
	for _, name := range cfg.ProviderNames() {
		if _, ps, _ := cfg.LookupProvider(name); ps.LooksFor() {
			found[ps.BaseURL] = model.Local{}
			if _, known := p.local.found[ps.BaseURL]; !known {
				stale = true
			}
		}
	}
	if !stale || len(found) == 0 {
		return
	}
	p.local.busy = true
	var asked sync.WaitGroup
	for u := range found {
		asked.Go(func() {
			l := model.LookLocal(context.Background(), u)
			p.mu.Lock()
			defer p.mu.Unlock()
			found[u] = l
		})
	}
	go func() {
		asked.Wait()
		p.mu.Lock()
		defer p.mu.Unlock()
		p.local = localLook{at: time.Now(), found: found}
	}()
}

// addLocal puts what is known of the servers on this computer into entries
// and reports whether a look is under way.
func (p *providerSet) addLocal(cfg *config.Config, entries []api.ProviderModels) (busy bool) {
	p.mu.Lock()
	look := p.local
	p.mu.Unlock()
	for i := range entries {
		e := &entries[i]
		_, ps, _ := cfg.LookupProvider(e.Name)
		l, known := look.found[ps.BaseURL]
		if !known || !ps.LooksFor() || e.Active && cfg.BaseURL != ps.BaseURL {
			continue
		}
		e.Reachable, e.Detected = &l.Reachable, &l.Detected
		if e.Active { // asked as the person set it up
			continue
		}
		if l.NeedsKey {
			e.Error = "it asks for a key"
			continue // usable when the settings name its models
		}
		e.Configured = l.Detected
		if len(l.Models) > 0 {
			e.Models, e.Source = allowedModels(cfg.Settings().AvailableModels, l.Models), "live"
		}
	}
	return look.busy
}
