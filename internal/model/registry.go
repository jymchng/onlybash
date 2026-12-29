package model

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
)

// Provider definitions (names, base URLs, key variables, default models)
// are data, owned by internal/config (defaults/providers.json plus the
// settings files). This package only speaks the wire protocols.

// Wire is the HTTP API a provider speaks.
type Wire string

const (
	// WireAnthropic is the Anthropic Messages API.
	WireAnthropic Wire = "anthropic"
	// WireOpenAI is the OpenAI Chat Completions API, which most providers and
	// local servers implement.
	WireOpenAI Wire = "openai"
	// WireResponses is OpenAI's Responses API with an API key.
	WireResponses Wire = "responses"
	// WireCodex is the ChatGPT subscription's Responses API, signed in with
	// `onlybash auth login codex`.
	WireCodex Wire = "codex"
	// WireFake is the in-process scripted provider used for tests.
	WireFake Wire = "fake"
)

// ModelInfo is what a provider's /models endpoint says about one model.
// Only the ID is always there; pricing and context length are filled when
// the provider publishes them (OpenRouter and some gateways do). OnlyBash
// keeps no table of its own: model details come from the provider or from
// settings, never from code.
type ModelInfo struct {
	ID string `json:"id"`
	// Pricing is in USD per million tokens; nil when the provider does
	// not say.
	Pricing *Pricing `json:"pricing,omitempty"`
	// ContextLength is the context window in tokens, 0 when unknown.
	ContextLength int `json:"context_length,omitempty"`
	// NoVision is true when the provider says that the model takes no images.
	NoVision bool `json:"no_vision,omitempty"`
	// NoTools is true when the provider says that the model takes no tools.
	NoTools bool `json:"no_tools,omitempty"`
}

// ListModels asks the provider for its model ids (GET {base}/models, which
// the OpenAI and Anthropic APIs and most compatible servers implement), in
// the provider's own order.
func ListModels(ctx context.Context, cfg ProviderConfig) ([]string, error) {
	infos, err := ListModelInfo(ctx, cfg)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(infos))
	for i, m := range infos {
		ids[i] = m.ID
	}
	return ids, nil
}

// ListModelInfo is ListModels with whatever details the provider returns.
func ListModelInfo(ctx context.Context, cfg ProviderConfig) ([]ModelInfo, error) {
	wire := cfg.wire()
	if wire == WireCodex {
		ids, err := codexModels(ctx, cfg)
		out := make([]ModelInfo, len(ids))
		for i, id := range ids {
			out[i] = ModelInfo{ID: id}
		}
		return out, err
	}
	if cfg.Cloud != nil {
		return cfg.Cloud.list(ctx, cfg)
	}
	var url string
	switch wire {
	case WireAnthropic:
		url = cfg.anthropicURL("models?limit=1000")
	case WireOpenAI, WireResponses:
		url = cfg.modelsURL()
	default:
		return nil, errs.Errorf("provider %q does not list models", cfg.Name)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if wire == WireAnthropic {
		cfg.setAuth(req, "x-api-key", false)
		calls.SetHeader(req.Header, "anthropic-version", "2023-06-01")
	} else {
		cfg.setAuth(req, "Authorization", true)
	}
	resp, err := clientOr(cfg.HTTPClient).Do(req)
	if err != nil {
		return nil, connectionProblem(cfg, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, statusProblem(cfg, "", url, resp.StatusCode, raw)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, connectionProblem(cfg, err)
	}
	infos, _, err := parseModelList(raw)
	if err != nil {
		return nil, notAPIProblem(cfg, url, raw, err)
	}
	return infos, nil
}

// parseModelList reads the answer of a /models endpoint. isList is false for
// JSON that is no such answer, though it can be read as an empty one.
func parseModelList(raw []byte) (out []ModelInfo, isList bool, err error) {
	var body struct {
		Object any `json:"object"` // of any kind: a hosted list was never held to it
		Data   []struct {
			ID            string `json:"id"`
			ContextLength int    `json:"context_length"`
			ContextWindow int    `json:"context_window"`
			MaxContext    any    `json:"max_context_length"` // Mistral's
			// Anthropic's; other lists may mean something else by the names.
			MaxInput  any `json:"max_input_tokens"`
			Lifecycle any `json:"lifecycle"`
			// OpenRouter-style prices: USD per token, as strings.
			Pricing      map[string]any  `json:"pricing"`
			Architecture json.RawMessage `json:"architecture"`
			Capabilities json.RawMessage `json:"capabilities"`
			Parameters   json.RawMessage `json:"supported_parameters"` // OpenRouter's
		} `json:"data"`
		Models []struct { // Gemini native shape, for completeness
			Name            string `json:"name"`
			InputTokenLimit int    `json:"inputTokenLimit"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, false, err
	}
	seen := map[string]bool{}
	add := func(m ModelInfo) {
		if m.ID != "" && !seen[m.ID] {
			seen[m.ID] = true
			out = append(out, m)
		}
	}
	for _, d := range body.Data {
		if d.Lifecycle == "retired" {
			continue // a request for it fails
		}
		input, _ := d.MaxInput.(float64)
		context, _ := d.MaxContext.(float64)
		add(ModelInfo{ID: d.ID, ContextLength: max(d.ContextLength, d.ContextWindow, int(input), int(context)), Pricing: perTokenPricing(d.Pricing), NoVision: noImageInput(d.Architecture, d.Capabilities), NoTools: noToolUse(d.Parameters, d.Capabilities)})
	}
	for _, m := range body.Models {
		add(ModelInfo{ID: strings.TrimPrefix(m.Name, "models/"), ContextLength: m.InputTokenLimit})
	}
	return out, len(out) > 0 || len(body.Data) == 0 && (body.Data != nil || body.Object == "list"), nil
}

// perTokenPricing reads an OpenRouter-style pricing object (USD per token,
// numbers or strings) into per-million rates; nil when absent or unusable.
func perTokenPricing(p map[string]any) *Pricing {
	if len(p) == 0 {
		return nil
	}
	num := func(keys ...string) (float64, bool) {
		for _, k := range keys {
			switch v := p[k].(type) {
			case float64:
				return v * 1e6, true
			case string:
				var f float64
				if _, err := fmt.Sscan(v, &f); err == nil {
					return f * 1e6, true
				}
			}
		}
		return 0, false
	}
	in, ok1 := num("prompt", "input")
	outRate, ok2 := num("completion", "output")
	if !ok1 || !ok2 || in < 0 || outRate < 0 {
		return nil // e.g. "-1" for a router whose price varies
	}
	pr := &Pricing{InputPerMTok: in, OutputPerMTok: outRate, Known: true}
	pr.CacheReadPerMTok, _ = num("input_cache_read", "cache_read")
	pr.CacheWritePerMTok, _ = num("input_cache_write", "cache_write")
	return pr
}

// errNoModel is returned when neither the request nor the provider names a
// model: OnlyBash has no built-in model names to fall back on.
func errNoModel(provider string) error {
	if provider == "" {
		provider = "provider"
	}
	return errs.Errorf("%s: no model chosen: set \"model\" in settings (or providers.%s.model), pick one with /model, or enable discoverModels so the provider's /models list supplies one", provider, provider)
}

// noImageInput reads whether a model takes no images from its entry in a
// model list: OpenRouter's architecture.input_modalities, Mistral's
// capabilities.vision or Anthropic's capabilities.image_input.supported. A
// list that has none of them says nothing.
func noImageInput(architecture, capabilities json.RawMessage) bool {
	var a struct {
		Input []string `json:"input_modalities"`
	}
	if json.Unmarshal(architecture, &a) == nil && len(a.Input) > 0 {
		return !slices.Contains(a.Input, "image")
	}
	var c struct {
		Vision     *bool `json:"vision"`
		ImageInput *struct {
			Supported bool `json:"supported"`
		} `json:"image_input"`
	}
	if json.Unmarshal(capabilities, &c) != nil {
		return false // another server's meaning of the word
	}
	return c.Vision != nil && !*c.Vision || c.ImageInput != nil && !c.ImageInput.Supported
}
