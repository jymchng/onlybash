package model

import (
	"errors"
	"strings"
	"sync"
)

// noTemperature remembers the endpoints and models that refused a request
// for its temperature, so that only the first request is sent twice. Which
// models do is not known in advance, and it changes.
var noTemperature sync.Map

// withoutRefusedTemperature runs call with req, and once more without a
// temperature when the server refuses the request because of it. A refusal
// comes before any text, so nothing is streamed twice.
func withoutRefusedTemperature(cfg ProviderConfig, req Request, call func(Request) (*Response, error)) (*Response, error) {
	if req.Temperature == 0 {
		return call(req)
	}
	name := req.Model
	if name == "" {
		name = cfg.Model
	}
	key := cfg.Name + "\x00" + cfg.BaseURL + "\x00" + name
	if _, refused := noTemperature.Load(key); refused {
		req.Temperature = 0
		return call(req)
	}
	resp, err := call(req)
	if !errors.Is(err, ErrInvalidRequest) || !strings.Contains(strings.ToLower(err.Error()), "temperature") {
		return resp, err
	}
	req.Temperature = 0
	resp, err = call(req)
	if err == nil {
		noTemperature.Store(key, true)
	}
	return resp, err
}
