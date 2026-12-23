package model

import (
	"errors"
	"strings"
	"sync"
)

// noEffort remembers the endpoints and models that refused a request for its
// effort, for as long as this process runs (card #321).
var noEffort sync.Map

// effortNames are the words a refusal of the effort uses. The request's own
// text may say "effort", so that word alone does not count.
var effortNames = []string{"output_config", "reasoning_effort", "reasoning.effort", "effort parameter"}

// refusesEffort reports whether a refusal is about the effort.
func refusesEffort(text string) bool {
	text = strings.ToLower(text)
	for _, n := range effortNames {
		if strings.Contains(text, n) {
			return true
		}
	}
	return false
}

// withoutRefusedEffort runs call with req, and once more without an effort
// when the server refuses the request because of it. The response says so
// (EffortRefused), also when an earlier refusal kept the effort out.
func withoutRefusedEffort(cfg ProviderConfig, req Request, call func(Request) (*Response, error)) (*Response, error) {
	if cfg.Reasoning.never() {
		req.Effort = ""
	}
	if req.Effort == "" {
		return call(req)
	}
	name := firstNonEmpty(req.Model, cfg.Model)
	key := cfg.Name + "\x00" + cfg.BaseURL + "\x00" + name
	wanted := req.Effort
	_, refused := noEffort.Load(key)
	if !refused {
		resp, err := call(req)
		if !errors.Is(err, ErrInvalidRequest) || !refusesEffort(err.Error()) {
			return resp, err
		}
	}
	req.Effort = ""
	resp, err := call(req)
	if err == nil {
		noEffort.Store(key, true)
		resp.EffortRefused = &EffortRefusal{Provider: cfg.displayName(), Model: name, Effort: wanted}
	}
	return resp, err
}
