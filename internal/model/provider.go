package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/envvar"
)

// ProviderConfig selects and configures a model provider. BaseURL overrides the
// provider default and is useful for gateways and OpenAI-compatible servers;
// HTTPClient overrides the default client for tests and custom transports.
type ProviderConfig struct {
	Name    string
	Model   string
	APIKey  string
	BaseURL string
	// Wire overrides the API dialect for a custom provider name that is not
	// in the registry ("openai" or "anthropic").
	Wire Wire
	// AuthHeader sends the key in this header verbatim instead of the
	// dialect's default ("Authorization: Bearer" or "x-api-key").
	AuthHeader string
	// KeyOptional lets a provider run without a key (settings "auth":
	// "none" or "optional", e.g. a local server or a keyless gateway); no
	// auth header is sent when the key is empty.
	KeyOptional bool
	// Headers are extra request headers (e.g. OpenRouter's HTTP-Referer).
	Headers map[string]string
	// TokenSource supplies an OAuth access token and account id per request
	// (the chatgpt provider).
	TokenSource func(ctx context.Context) (token, accountID string, err error)
	HTTPClient  *http.Client

	// ExactBaseURL uses an OpenAI-style BaseURL verbatim (it already holds
	// the version segment, e.g. ".../v1" or ".../v1beta/openai"). When false
	// a missing "/v1" is added, the legacy ONLYBASH_BASE_URL behaviour.
	// Anthropic-style roots never include the version; it is always added.
	ExactBaseURL bool

	// PromptCache is how this provider is told what to cache; CacheAuto
	// picks by API and host.
	PromptCache CacheStyle
}

// NewFromConfig constructs a provider for cfg.Wire. When Wire is empty the
// legacy provider names select it ("anthropic"/"claude", "openai" and
// "openai-compatible", "chatgpt", "fake"); provider definitions themselves
// live in internal/config.
func NewFromConfig(cfg ProviderConfig) (Provider, error) {
	switch cfg.wire() {
	case WireAnthropic:
		return NewAnthropic(cfg)
	case WireOpenAI:
		return NewOpenAI(cfg)
	case WireCodex:
		return NewCodex(cfg)
	case WireFake:
		return NewFake(nil), nil
	}
	if strings.TrimSpace(cfg.Name) == "" {
		return nil, fmt.Errorf("model: provider name is required")
	}
	if cfg.Wire != "" {
		return nil, fmt.Errorf("model: provider %q: unknown api %q (want openai, anthropic or codex)", cfg.Name, cfg.Wire)
	}
	return nil, fmt.Errorf("model: unknown provider %q (define it in settings with an \"api\")", cfg.Name)
}

// wire is cfg.Wire, or the wire a legacy provider name implies.
func (cfg ProviderConfig) wire() Wire {
	if cfg.Wire != "" {
		return cfg.Wire
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Name)) {
	case "anthropic", "claude":
		return WireAnthropic
	case "openai", "openai-compatible", "openai_compatible", "compatible":
		return WireOpenAI
	case "chatgpt", "codex":
		return WireCodex
	case "fake":
		return WireFake
	}
	return ""
}

// openaiURL is the OpenAI-style endpoint for path: BaseURL verbatim when
// ExactBaseURL, else with "/v1" added when missing.
func (cfg ProviderConfig) openaiURL(path string) string {
	base := baseURLOr(cfg.BaseURL, "https://api.openai.com/v1")
	if cfg.ExactBaseURL {
		return base + "/" + path
	}
	return endpointURL(base, "v1", path)
}

// anthropicURL is the Anthropic-style endpoint: the root plus "/v1/<path>",
// tolerating a root that already ends in "/v1".
func (cfg ProviderConfig) anthropicURL(path string) string {
	return endpointURL(baseURLOr(cfg.BaseURL, "https://api.anthropic.com"), "v1", path)
}

// setAuth applies the key and extra headers to r. defHeader is the dialect's
// header; bearer says whether its value takes a "Bearer " prefix. The
// session-id headers go first, so a configured header of the same name wins.
func (cfg ProviderConfig) setAuth(r *http.Request, defHeader string, bearer bool) {
	setSessionHeaders(r)
	for k, v := range cfg.Headers {
		r.Header.Set(k, v)
	}
	if cfg.APIKey == "" {
		return
	}
	switch {
	case cfg.AuthHeader != "":
		r.Header.Set(cfg.AuthHeader, cfg.APIKey)
	case bearer:
		r.Header.Set(defHeader, "Bearer "+cfg.APIKey)
	default:
		r.Header.Set(defHeader, cfg.APIKey)
	}
}

// DefaultRequestTimeout bounds a single completion request. Without it a stalled
// provider would silently consume the whole run budget; a model turn should
// either finish or fail in minutes, not hang.
const DefaultRequestTimeout = 5 * time.Minute

// defaultHTTPClient is used when the caller supplies none. It has a bounded
// timeout so a hung provider fails the turn instead of blocking until the run
// deadline.
var defaultHTTPClient = sync.OnceValue(func() *http.Client { return &http.Client{Timeout: requestTimeout()} })

// requestTimeout is API_TIMEOUT_MS (Claude Code's variable), else
// DefaultRequestTimeout.
func requestTimeout() time.Duration {
	if d, ok := envvar.Millis("API_TIMEOUT_MS"); ok && d > 0 {
		return d
	}
	return DefaultRequestTimeout
}

// clientOr returns cfg.Client or a bounded default HTTP client.
func clientOr(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return defaultHTTPClient()
}

// baseURLOr returns cfg.BaseURL without a trailing slash, or def.
func baseURLOr(cfg, def string) string {
	u := strings.TrimSpace(cfg)
	if u == "" {
		u = def
	}
	return strings.TrimRight(u, "/")
}

// endpointURL joins a base URL and a provider path, tolerating bases that
// already end in the API version prefix.
func endpointURL(base, version, path string) string {
	if strings.HasSuffix(base, "/"+version) {
		return base + "/" + path
	}
	return base + "/" + version + "/" + path
}

// retryPolicy caps retries and controls the backoff used for 429/5xx responses.
type retryPolicy struct {
	attempts int           // total attempts, including the first
	backoff  func(int) int // milliseconds before retry n (1-based)
}

// defaultRetry attempts each request three times, backing off exponentially.
// ONLYBASH_MAX_RETRIES (Claude Code's CLAUDE_CODE_MAX_RETRIES) sets the
// number of retries after the first attempt.
var defaultRetry = retryPolicy{
	attempts: retryAttempts(),
	backoff:  func(n int) int { return 100 * (1 << min(n-1, 8)) },
}

func retryAttempts() int {
	if n, ok := envvar.Int("ONLYBASH_MAX_RETRIES"); ok {
		return n + 1
	}
	return 3
}

// withExtraBody merges ONLYBASH_EXTRA_BODY (Claude Code's
// CLAUDE_CODE_EXTRA_BODY), a JSON object, into the top level of a request
// body. A malformed value is ignored.
func withExtraBody(payload []byte) []byte {
	extra := envvar.Get("ONLYBASH_EXTRA_BODY")
	if extra == "" {
		return payload
	}
	var add, body map[string]any
	if json.Unmarshal([]byte(extra), &add) != nil || json.Unmarshal(payload, &body) != nil {
		return payload
	}
	for k, v := range add {
		body[k] = v
	}
	if out, err := json.Marshal(body); err == nil {
		return out
	}
	return payload
}

// streamRetryAttempts is how many times a request whose response stream
// failed transiently (ErrTransient) is sent in all: ONLYBASH_MAX_RETRIES
// retries after the first, else 5 attempts.
func streamRetryAttempts() int {
	if n, ok := envvar.Int("ONLYBASH_MAX_RETRIES"); ok {
		return max(1, n+1)
	}
	return 5
}

// streamBackoff is the wait in milliseconds before stream retry n
// (1-based): 0.5s, 1s, 2s, 4s, then 8s.
var streamBackoff = func(n int) int { return 500 * (1 << min(n-1, 4)) }

// retryTransient runs one streamed request and sends it again, after a
// backoff, while it fails with ErrTransient. Text a failed attempt streamed
// is withdrawn (StreamHandler.Restart) before the retry, so it cannot
// duplicate output. The last error is returned when attempts run out.
func retryTransient(ctx context.Context, st *streamState, attempt func() (*Response, error)) (*Response, error) {
	attempts := streamRetryAttempts()
	for n := 1; ; n++ {
		resp, err := attempt()
		if err == nil || !errors.Is(err, ErrTransient) || n >= attempts || ctx.Err() != nil {
			return resp, err
		}
		sleepBackoff(ctx, streamBackoff(n))
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Text the failed attempt already streamed is withdrawn first, so
		// the retry's text does not repeat it.
		st.restart()
	}
}

// isRetryableStatus reports whether an HTTP status warrants a retry.
func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

// isContextOverflow reports whether a 400-class error body describes an
// over-long prompt.
func isContextOverflow(body string) bool {
	b := strings.ToLower(body)
	if !strings.Contains(b, "context") && !strings.Contains(b, "prompt") &&
		!strings.Contains(b, "tokens") {
		return false
	}
	for _, hint := range []string{"length", "too long", "too many", "maximum", "exceed", "limit"} {
		if strings.Contains(b, hint) {
			return true
		}
	}
	return false
}
