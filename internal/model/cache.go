package model

import (
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// PromptCache is the per-request prompt-caching policy. Each provider applies
// it in its own dialect (see CacheStyle); a provider with automatic prefix
// caching needs nothing beyond a stable prompt prefix.
type PromptCache struct {
	// Key identifies the conversation (the session id). Providers that route
	// requests to a cache by key (OpenAI's prompt_cache_key, ChatGPT, xAI's
	// conversation header) use it; a stable key keeps hitting the same cache.
	Key string
	// TTL is the cache lifetime requested where the provider lets the caller
	// choose: "" or "5m" (the default) or "1h".
	TTL string
	// Disabled sends no caching hints at all.
	Disabled bool
}

// CacheStyle is how a provider is told what to cache.
type CacheStyle string

const (
	// CacheAuto picks the style from the provider's API and host.
	CacheAuto CacheStyle = ""
	// CacheControl marks cache breakpoints with cache_control blocks
	// (Anthropic, and gateways that forward to Anthropic or Gemini, such as
	// OpenRouter).
	CacheControl CacheStyle = "cache_control"
	// CacheKey sends a conversation key (OpenAI prompt_cache_key, ChatGPT).
	CacheKey CacheStyle = "key"
	// CacheOff sends nothing; the provider's automatic caching still applies.
	CacheOff CacheStyle = "off"
)

// ParseCacheStyle reads a provider's "promptCache" setting.
func ParseCacheStyle(s string) (CacheStyle, error) {
	switch v := CacheStyle(strings.ToLower(strings.TrimSpace(s))); v {
	case CacheAuto, CacheControl, CacheKey, CacheOff:
		return v, nil
	case "auto":
		return CacheAuto, nil
	case "none", "false":
		return CacheOff, nil
	}
	return "", errors.New(`promptCache must be "auto", "cache_control", "key" or "off"`)
}

// openAICacheStyle resolves CacheAuto for an OpenAI-dialect endpoint: OpenAI
// and Azure route by prompt_cache_key; gateways that front Anthropic models
// take cache_control parts; everything else (DeepSeek, Gemini, Groq,
// Mistral, local servers…) caches prefixes automatically.
func openAICacheStyle(style CacheStyle, baseURL string) CacheStyle {
	if style != CacheAuto {
		return style
	}
	host := ""
	if u, err := url.Parse(baseURL); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	switch {
	case host == "" || host == "api.openai.com" || strings.HasSuffix(host, ".openai.azure.com"):
		return CacheKey
	case host == "openrouter.ai" || strings.HasSuffix(host, "opencode.ai") || strings.HasSuffix(host, "commandcode.ai"):
		return CacheControl
	}
	return CacheOff
}

// ttlValue is the cache_control ttl to send, or "" for the default 5m.
// "24h" asks OpenAI-dialect providers for extended retention; Anthropic's
// longest explicit lifetime is 1h, so that is what it gets there.
func (c PromptCache) ttlValue() string {
	switch strings.ToLower(strings.TrimSpace(c.TTL)) {
	case "1h", "24h":
		return "1h"
	}
	return ""
}

// retentionValue is the extended prompt-cache retention to request from
// providers that take one explicitly (OpenAI and the Responses API:
// "prompt_cache_retention": "24h"). "" keeps the provider's in-memory
// default. A 1h request maps to the 24h tier: those APIs offer only the
// default or 24h.
func (c PromptCache) retentionValue() string {
	switch strings.ToLower(strings.TrimSpace(c.TTL)) {
	case "1h", "24h":
		return "24h"
	}
	return ""
}

var (
	capNumber   = lazyregexp.New(`\d[\d,_]*`)
	capStatus   = lazyregexp.New(`(HTTP|status) \d{3}\b`)
	capKeywords = lazyregexp.New(`(?i)max_tokens|max_completion_tokens|max_output_tokens|maximum (allowed )?(number of )?(output|completion) tokens|output tokens`)
)

// OutputCapFromError reads a model's output-token limit from an error that
// rejected requested as too many ("max_tokens: 128000 > 64000, which is the
// maximum allowed…", "supports at most 16384 completion tokens", "must be
// less than or equal to `32768`"). It returns the largest number named in
// the message that is below requested.
func OutputCapFromError(err error, requested int) (int, bool) {
	if err == nil || requested <= 0 {
		return 0, false
	}
	msg := capStatus.ReplaceAllString(err.Error(), "") // 400 is no limit
	if !capKeywords.MatchString(msg) {
		return 0, false
	}
	best := 0
	for _, m := range capNumber.FindAllString(msg, -1) {
		n, perr := strconv.Atoi(strings.NewReplacer(",", "", "_", "").Replace(m))
		if perr != nil || n < 256 || n >= requested {
			continue
		}
		if n > best {
			best = n
		}
	}
	return best, best > 0
}
