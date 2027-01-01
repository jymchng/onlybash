package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/netenv"
)

// ProviderConfig selects and configures a model provider. BaseURL overrides the
// provider default and is useful for gateways and OpenAI-compatible servers;
// HTTPClient overrides the default client for tests and custom transports.
type ProviderConfig struct {
	Name   string
	Model  string
	APIKey string
	// KeySource says where APIKey came from ("$OPENAI_API_KEY"), for messages.
	KeySource string
	BaseURL   string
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

	// Cloud is set for an API that a cloud hosts with credentials of its own.
	Cloud Cloud

	// Reasoning is how this provider's reasoning is kept and sent back.
	Reasoning ReasoningConfig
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
	case WireResponses:
		return &Responses{cfg: cfg}, nil
	case WireCodex:
		return NewCodex(cfg)
	case WireFake:
		return NewFake(nil), nil
	}
	if strings.TrimSpace(cfg.Name) == "" {
		return nil, errs.Errorf("model: provider name is required")
	}
	if cfg.Wire != "" {
		return nil, errs.Errorf("model: provider %q: unknown api %q (want openai, responses, anthropic or codex)", cfg.Name, cfg.Wire)
	}
	return nil, errs.Errorf("model: unknown provider %q (define it in settings with an \"api\")", cfg.Name)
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
		calls.SetHeader(r.Header, k, v)
	}
	if cfg.APIKey == "" {
		return
	}
	switch {
	case cfg.AuthHeader != "":
		calls.SetHeader(r.Header, cfg.AuthHeader, cfg.APIKey)
	case bearer:
		calls.SetHeader(r.Header, defHeader, "Bearer "+cfg.APIKey)
	default:
		calls.SetHeader(r.Header, defHeader, cfg.APIKey)
	}
}

// DefaultRequestTimeout bounds the wait for an answer to begin, as in Claude
// Code, and an answer that is not streamed as a whole. Without it a stalled
// provider would silently consume the whole run budget; a model turn should
// either finish or fail in minutes, not hang.
const DefaultRequestTimeout = 10 * time.Minute

// noTimeout stands for API_TIMEOUT_MS=0, and is the most it can be.
const noTimeout = math.MaxInt32 * time.Millisecond

// defaultHTTPClient is used when the caller supplies none. It has a bounded
// timeout so a hung provider fails the turn instead of blocking until the run
// deadline.
var defaultHTTPClient = sync.OnceValue(func() *http.Client {
	limit := requestTimeout()
	if limit == noTimeout {
		limit = 5 * time.Minute // as in Claude Code: a whole answer always has a limit
	}
	return &http.Client{Timeout: limit, Transport: modelTransport}
})

// idleConnsPerHost is how many connections to one provider wait for the next
// request. Go's default of 2 makes many turns at once open, and shake hands
// on, a new connection for almost each request. Unused ones close after 90
// seconds (IdleConnTimeout, from Go's default transport).
const idleConnsPerHost = 1000

// modelTransport carries every model request, so that all of them share one
// pool of connections. Proxies and certificates are netenv's.
var modelTransport = netenv.New(func(tr *http.Transport) {
	tr.ResponseHeaderTimeout = requestTimeout()
	tr.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	tr.MaxIdleConns, tr.MaxIdleConnsPerHost = 0, idleConnsPerHost // 0: no limit for all hosts together
})

// lastBytesWait is how long the end of a body may take after its last event;
// tests on a slow machine give it longer.
var lastBytesWait = 50 * time.Millisecond

// readToEnd reads what follows the last event of a stream: nothing, but only
// a body read to its end leaves its connection for the next request (before
// Go 1.27). A server that does not end the body is not waited for: stop ends
// the request.
func readToEnd(body io.Reader, stop context.CancelFunc) {
	t := time.AfterFunc(lastBytesWait, stop)
	defer t.Stop()
	_, _ = io.CopyN(io.Discard, body, 4096)
}

// requestTimeout is API_TIMEOUT_MS (Claude Code's variable), else
// DefaultRequestTimeout.
func requestTimeout() time.Duration {
	if d, ok := envvar.Millis("API_TIMEOUT_MS"); ok {
		if d == 0 {
			return noTimeout
		}
		return min(d, noTimeout)
	}
	return DefaultRequestTimeout
}

// clientOr returns cfg.Client or a bounded default HTTP client.
//
//go:noinline
func clientOr(c *http.Client) *http.Client {
	if c != nil {
		if _, ok := c.Transport.(*headed); ok { // the default one in all else
			out := *c
			out.Timeout = defaultHTTPClient().Timeout
			return &out
		}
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

// Request retries (PRD-045). A request the provider refuses for a reason
// that passes (429 rate limited, 408, 5xx and Anthropic's 529 overloaded) or
// that never connected is sent again after a jittered exponential backoff
// that honours the provider's own guidance (Retry-After and the rate-limit
// reset headers), within a bounded number of attempts and a bounded total
// wait. Every wait is reported to the caller (RetryNotifier), so a person
// sees "rate limited · retrying in 8s (3/10)" instead of a silent spinner.

// RetryInfo describes one wait before a request is sent again.
type RetryInfo struct {
	Attempt     int           // the attempt that failed (1-based)
	MaxAttempts int           // attempts allowed in all
	Delay       time.Duration // how long until the next attempt
	Status      int           // HTTP status of the refusal; 0 for a connection failure
	Reason      string        // the provider's error type and message, or the connection error
	RetryAfter  time.Duration // what the provider asked for, 0 when it said nothing
	Host        string        // the server that was asked, "" when a stream broke
	Waited      time.Duration // how long the attempt got no answer at all; 0 for another failure
	SignIn      string        // a line of the command that signs in again, which the request waits for
}

// RetryNotifier receives each wait. It must not block.
type RetryNotifier func(RetryInfo)

type retryNotifierKey struct{}

// WithRetryNotifier returns a context whose model requests report their
// retry waits to fn.
func WithRetryNotifier(ctx context.Context, fn RetryNotifier) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, retryNotifierKey{}, fn)
}

func retryNotifier(ctx context.Context) RetryNotifier {
	fn, _ := ctx.Value(retryNotifierKey{}).(RetryNotifier)
	return fn
}

// retryPolicy bounds how often and how long a request is retried.
type retryPolicy struct {
	attempts int           // total attempts, including the first
	base     time.Duration // backoff before the first retry
	cap      time.Duration // largest computed backoff
	maxWait  time.Duration // most time spent waiting across all retries
}

// retryBase is the first backoff; tests shorten it.
var retryBase = time.Second

// retryJitter scales a backoff into [0.5, 1.0) of itself, so clients that
// failed together do not retry together.
var retryJitter = func() float64 { return 0.5 + rand.Float64()*0.5 }

// currentRetry reads the policy: ONLYBASH_MAX_RETRIES retries after the
// first attempt (default 9, so 10 attempts as Claude Code's
// CLAUDE_CODE_MAX_RETRIES), backoff from 1 s doubling to 32 s, and at most
// ONLYBASH_MAX_RETRY_WAIT_MS of waiting in all (default 5 minutes).
func currentRetry() retryPolicy {
	p := retryPolicy{attempts: retryAttempts(), base: retryBase, cap: 32 * retryBase, maxWait: 5 * time.Minute}
	if d, ok := envvar.Millis("ONLYBASH_MAX_RETRY_WAIT_MS"); ok && d >= 0 {
		p.maxWait = d
	}
	return p
}

// RetryLimits are how often a model request is sent in all and how long it
// waits between, with the variables that set them, for onlybash doctor.
func RetryLimits() string {
	p := currentRetry()
	return fmt.Sprintf("at most %d attempts (ONLYBASH_MAX_RETRIES) and %s of waiting (ONLYBASH_MAX_RETRY_WAIT_MS)", p.attempts, p.maxWait)
}

// Retries is how often a request is sent again here, for a person to see.
func Retries() map[string]any {
	p := currentRetry()
	return map[string]any{"requests": p.attempts - 1, "streams": streamRetryAttempts() - 1, "max_wait_ms": p.maxWait.Milliseconds()}
}

func retryAttempts() int {
	if n, ok := envvar.Int("ONLYBASH_MAX_RETRIES"); ok {
		return max(1, n+1)
	}
	return 10
}

// backoff is the jittered wait before retry n (1-based).
func (p retryPolicy) backoff(n int) time.Duration {
	d := p.base << min(n-1, 16)
	if d > p.cap || d <= 0 {
		d = p.cap
	}
	return time.Duration(float64(d) * retryJitter())
}

// delay is the wait before retry n, when the provider asked for asked (0:
// nothing) and left may still be waited in all. The provider's own wait is
// the same for everyone it refused: a part on top of it keeps hundreds of
// turns from coming back in the same moment.
func (p retryPolicy) delay(n int, asked, left time.Duration) time.Duration {
	if asked <= 0 {
		return p.backoff(n)
	}
	spread := time.Duration(rand.Float64() * float64(max(p.base, asked/10)))
	d := max(p.backoff(n), asked+spread)
	if d > left && asked <= left {
		return left // the part on top must not be why the request gives up
	}
	return d
}

// errRetryWait reports that the provider asked for a longer wait than the
// retry budget allows.
type errRetryWait struct {
	wait time.Duration
	plan bool // a used-up plan, whose error says enough
}

func (e errRetryWait) Error() string {
	return "it asks to wait " + waitWords(e.wait)
}

// waitWords is a wait in whole seconds: "2h", "1m30s".
func waitWords(d time.Duration) string {
	s := max(time.Second, d.Round(time.Second)).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// doWithRetry sends the request build makes, retrying connection failures
// and retryable statuses under the current policy. It returns the final
// response (body unread) or the last connection error. A refusal that is
// not retried — attempts or wait exhausted, or the provider asked for more
// than the remaining wait — is returned as the response, with gaveUp set
// when the provider's own wait was the reason. While the provider limits the
// rate, requests to modelName wait for each other (rateQueue).
func doWithRetry(ctx context.Context, modelName string, client *http.Client, build func() (*http.Request, error)) (resp *http.Response, gaveUp error, err error) {
	p := currentRetry()
	notify := retryNotifier(ctx)
	hush := silencesOf(ctx)
	var waited time.Duration
	var queue *rateTicket
	outcome, limitedFor := rateOther, time.Duration(0)
	over := func() {
		if queue != nil {
			queue.done(outcome, limitedFor)
		}
		outcome, limitedFor = rateOther, 0
	}
	defer func() { over() }()
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		req, err := build()
		if err != nil {
			return nil, nil, err
		}
		if queue == nil {
			queue = newRateTicket(req, modelName)
		}
		var told func(time.Duration)
		if attempt == 1 && notify != nil { // after a refusal it has been said
			told = func(left time.Duration) {
				notify(RetryInfo{MaxAttempts: p.attempts, Delay: left, Status: http.StatusTooManyRequests, Reason: "rate limited", Host: req.URL.Host})
			}
		}
		queue.wait(ctx, p.maxWait, told)
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		req, quiet := watchAnswer(ctx, req, attempt < p.attempts && hush.again())
		resp, err = client.Do(req)
		quiet.stop()
		info := RetryInfo{Attempt: attempt, MaxAttempts: p.attempts, Host: req.URL.Host}
		if err != nil {
			if staysBroken(err) {
				return nil, nil, err // say so now
			}
			if silentAnswer(err) {
				times, again := hush.add()
				err = &silentError{answerTimeout, times}
				if !again {
					return nil, nil, err
				}
				info.Waited, info.MaxAttempts = answerTimeout, min(attempt+1, p.attempts)
			}
			info.Reason = err.Error()
			if p, ok := connectionProblem(ProviderConfig{Name: "the provider"}, err).(*Problem); ok {
				info.Reason = p.What
			}
		} else if isRetryableStatus(resp.StatusCode) {
			info.Status = resp.StatusCode
			head, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			info.RetryAfter = retryAfter(resp.StatusCode, resp.Header, time.Now())
			if resp.StatusCode == http.StatusTooManyRequests {
				if info.RetryAfter = max(info.RetryAfter, bodyReset(head, time.Now())); info.RetryAfter == 0 {
					info.RetryAfter = saidWait(refusalReason(resp.StatusCode, head))
				}
			}
			info.Reason = refusalReason(resp.StatusCode, head)
			if resp.StatusCode == http.StatusTooManyRequests {
				outcome = rateHopeless
			}
			resp.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(head), resp.Body), resp.Body}
			if resp.StatusCode == http.StatusTooManyRequests && overRate.MatchString(string(head)) {
				return resp, nil, nil // more than a whole minute's tokens: no wait helps
			}
			if resp.Header.Get("X-Should-Retry") == "false" {
				return resp, nil, nil // OpenRouter knows that it does not help
			}
			if unsupportedImageInput(string(head)) {
				return resp, nil, nil // no wait gives the model eyes (PRD-073)
			}
			if code, msg := refusal(resp.StatusCode, head); outOfCredit(resp.StatusCode, code, msg) {
				return resp, nil, nil // waiting does not pay a bill
			} else if code == "usage_limit_reached" { // lasts for hours
				return resp, errRetryWait{info.RetryAfter, true}, nil
			}
		} else {
			outcome = rateAnswered
			return resp, nil, nil
		}
		delay := p.delay(attempt, info.RetryAfter, p.maxWait-waited)
		if info.Status == http.StatusTooManyRequests && info.RetryAfter <= p.maxWait {
			outcome, limitedFor = rateRefused, delay // for the others, too, if this one gives up
		}
		if attempt >= p.attempts || ctx.Err() != nil {
			if err != nil {
				return nil, nil, err
			}
			return resp, nil, nil
		}
		if waited+delay > p.maxWait {
			if err != nil {
				return nil, nil, err
			}
			if info.RetryAfter > 0 {
				gaveUp = errRetryWait{wait: info.RetryAfter}
				slog.Warn("the provider asks for a longer wait than ONLYBASH_MAX_RETRY_WAIT_MS allows; the request is not sent again",
					"host", info.Host, "status", info.Status, "asked", info.RetryAfter, "waited", waited, "allowed", p.maxWait)
			}
			return resp, gaveUp, nil
		}
		if resp != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
		}
		info.Delay = delay
		if notify != nil {
			notify(info)
		}
		waited += delay
		over()
		if info.Status != http.StatusTooManyRequests { // else its turn comes after the wait
			sleepFor(ctx, delay)
		}
	}
}

// retryAfter reads the provider's guidance: Retry-After (seconds or an HTTP
// date), then Anthropic's anthropic-ratelimit-*-reset (RFC 3339 times), then
// OpenAI's x-ratelimit-reset-* (durations such as "1s" or "6m0s"). The
// longest wait named wins, among the limits with nothing remaining when there are
// such; 0 means no guidance. The resets come with every
// answer and say nothing about a server's own failure.
func retryAfter(status int, h http.Header, now time.Time) time.Duration {
	if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if secs, err := strconv.ParseFloat(v, 64); err == nil && secs >= 0 {
			return time.Duration(secs * float64(time.Second))
		}
		if t, err := http.ParseTime(v); err == nil {
			return max(0, t.Sub(now))
		}
	}
	var out, used time.Duration // used: the longest of those that are used up
	if status != http.StatusTooManyRequests {
		return 0
	}
	left := func(name string) string { return h.Get(strings.Replace(name, "-reset", "-remaining", 1)) }
	for name, vals := range h {
		lower := strings.ToLower(name)
		if len(vals) == 0 {
			continue
		}
		v := strings.TrimSpace(vals[0])
		switch {
		case strings.HasPrefix(lower, "anthropic-ratelimit-") && strings.HasSuffix(lower, "-reset"):
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				out = max(out, t.Sub(now))
				if left(lower) == "0" {
					used = max(used, t.Sub(now))
				}
			}
		case lower == "x-ratelimit-reset":
			out = max(out, resetAt(v, now))
		case strings.HasPrefix(lower, "x-ratelimit-reset-"):
			if d, err := time.ParseDuration(v); err == nil {
				out = max(out, d)
				if left(lower) == "0" {
					used = max(used, d)
				}
			}
		}
	}
	if used > 0 {
		return used
	}
	return max(0, out)
}

var (
	// waitInText are OpenAI's "Please try again in 6m0s", Azure's "Please retry
	// after 26 seconds" and Google's "Please retry in 35.1s".
	waitInText = lazyregexp.New(`(?i)\b(?:try again|retry) (?:in|after) ((?:\d+(?:\.\d+)?(?:ms|h|m|s))+|\d+ (?:milli)?seconds?|\d+ minutes?)\b`)
	// overRate is a single request with more tokens than the rate allows in a
	// whole minute, as OpenAI and Groq say it. A shorter conversation helps.
	overRate = lazyregexp.New(`(?i)request too large for [^{}]*\blimit:? \d+, requested:? \d+`)
)

// saidWait is the wait that a refusal's text names, 0 without one.
func saidWait(text string) time.Duration {
	m := waitInText.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	n, unit, _ := strings.Cut(strings.ToLower(m[1]), " ")
	switch {
	case strings.HasPrefix(unit, "milli"):
		n += "ms"
	case strings.HasPrefix(unit, "second"):
		n += "s"
	case strings.HasPrefix(unit, "minute"):
		n += "m"
	}
	d, _ := time.ParseDuration(n)
	return d
}

// refusalReason is the provider's error type and message from a refused
// response's body ("overloaded_error: Overloaded"), or the status text.
func refusalReason(status int, body []byte) string {
	var e struct {
		Error struct {
			Type    string `json:"type"`
			Code    any    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	body = []byte(withoutData(string(body)))
	if json.Unmarshal(body, &e) == nil && (e.Error.Message != "" || e.Error.Type != "") {
		kind := e.Error.Type
		if kind == "" {
			if c, ok := e.Error.Code.(string); ok {
				kind = c
			}
		}
		if kind != "" && e.Error.Message != "" {
			return kind + ": " + e.Error.Message
		}
		return kind + e.Error.Message
	}
	if status == 529 {
		return "overloaded"
	}
	return strings.ToLower(http.StatusText(status))
}

func sleepFor(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// withExtraBody merges ONLYBASH_EXTRA_BODY (Claude Code's
// CLAUDE_CODE_EXTRA_BODY), a JSON object, into the top level of a request
// body. A malformed value is ignored. most is Request.EffortCap.
func withExtraBody(payload []byte, most string) []byte {
	extra := envvar.Get("ONLYBASH_EXTRA_BODY")
	if extra == "" {
		return payload
	}
	var add, body map[string]any
	if json.Unmarshal([]byte(extra), &add) != nil || json.Unmarshal(payload, &body) != nil {
		return payload
	}
	if most != "" {
		capExtraEffort(add, most)
		keepOwnEffort(add, body)
	}
	for k, v := range add {
		body[k] = v
	}
	if out, err := json.Marshal(body); err == nil {
		return out
	}
	return payload
}

// effortObjects are the fields whose "effort" is a level; the chat API has it
// in reasoning_effort.
var effortObjects = []string{"reasoning", "output_config"}

// capExtraEffort takes the levels above most, and what is no level, out of
// the extra body. It returns the first one it took, "" for none.
func capExtraEffort(add map[string]any, most string) (dropped string) {
	drop := func(in map[string]any, key string) {
		v, has := in[key]
		s, _ := v.(string)
		if at := slices.Index(EffortLevels, s); !has || at >= 0 && at <= slices.Index(EffortLevels, most) {
			return
		}
		delete(in, key)
		if s == "" && v != nil && v != "" {
			raw, _ := json.Marshal(v)
			s = string(raw)
		}
		if dropped == "" {
			dropped = s
		}
	}
	drop(add, "reasoning_effort")
	for _, k := range effortObjects {
		if in, ok := add[k].(map[string]any); ok {
			if drop(in, "effort"); len(in) == 0 {
				delete(add, k)
			}
		}
	}
	return dropped
}

// keepOwnEffort sees to it that an object of the extra body does not take the
// request's own level away with the object it replaces: the provider's
// default can be above the limit.
func keepOwnEffort(add, body map[string]any) {
	for _, k := range effortObjects {
		own, _ := body[k].(map[string]any)
		if own["effort"] == nil {
			continue
		}
		if in, ok := add[k].(map[string]any); !ok {
			delete(add, k)
		} else if in["effort"] == nil {
			in["effort"] = own["effort"]
		}
	}
}

// ExtraEffortDropped is the level of ONLYBASH_EXTRA_BODY that is not sent to a
// model whose limit is most, "" when nothing is left out.
func ExtraEffortDropped(most string) string {
	var add map[string]any
	if most == "" || json.Unmarshal([]byte(envvar.Get("ONLYBASH_EXTRA_BODY")), &add) != nil {
		return ""
	}
	return capExtraEffort(add, most)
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
// (1-based), before jitter: 0.5s, 1s, 2s, 4s, then 8s.
var streamBackoff = func(n int) int { return 500 * (1 << min(n-1, 4)) }

// retryTransient runs one streamed request and sends it again, after a
// backoff, while it fails with ErrTransient. Text a failed attempt streamed
// is withdrawn (StreamHandler.Restart) before the retry, so it cannot
// duplicate output. No tool has run by then: calls run only once the whole
// answer is there. The last error is returned when attempts run out.
func retryTransient(ctx context.Context, st *streamState, attempt func() (*Response, error)) (*Response, error) {
	attempts := streamRetryAttempts()
	hush := silencesOf(ctx)
	for n := 1; ; n++ {
		st.last = n >= attempts || !hush.again()
		resp, err := attempt()
		most, again := attempts, true
		silent := (*silentError)(nil)
		if errors.As(err, &silent) {
			if silent.times == 0 { // in the stream; before it, doWithRetry counts
				silent.times, again = hush.add()
			} else {
				again = false
			}
			most = min(n+1, attempts)
		}
		if err == nil || !errors.Is(err, ErrTransient) || !again || n >= attempts || ctx.Err() != nil {
			if silent != nil && ctx.Err() == nil {
				return nil, silent.problem()
			}
			return resp, brokeOffProblem(err, n)
		}
		// Streams one gateway cut off together do not come back together.
		delay := time.Duration(float64(streamBackoff(n)) * retryJitter() * float64(time.Millisecond))
		if notify := retryNotifier(ctx); notify != nil {
			notify(RetryInfo{Attempt: n, MaxAttempts: most, Delay: delay, Reason: "response stream interrupted: " + err.Error()})
		}
		sleepFor(ctx, delay)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Text the failed attempt already streamed is withdrawn first, so
		// the retry's text does not repeat it.
		st.restart()
	}
}

// isRetryableStatus reports whether an HTTP status warrants a retry: rate
// limited (429), request timeout (408) and server errors including
// Anthropic's 529 overloaded.
func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusRequestTimeout || code >= 500
}

// IsContextOverflow reports whether err says the request is longer than the
// model reads.
func IsContextOverflow(err error) bool {
	return errors.Is(err, ErrContextOverflow) || err != nil && isContextOverflow(err.Error()) && !errors.Is(err, ErrRateLimited)
}

// isContextOverflow reports whether a provider's words describe a prompt that
// is too long. A limit on the answer (max_tokens) or on another field is not
// one: a shorter conversation would not help.
func isContextOverflow(s string) bool {
	s = strings.ToLower(s)
	if strings.Contains(s, "too many tokens") && (strings.Contains(s, "please wait") || strings.Contains(s, " per ")) {
		return false // Bedrock's limit of the rate
	}
	for _, words := range []string{
		"context_length_exceeded", "context length", "context window", "context limit", "context size", "maximum context",
		"prompt is too long", "prompt too long", "maximum prompt length", "input is too long", "input token count",
		"too many tokens", "request too large", "reduce the length of the messages",
	} {
		if strings.Contains(s, words) {
			return true
		}
	}
	return false
}

// ImageRefused reports whether a provider refused a request because of a
// picture in it: its size, or that it is damaged.
func ImageRefused(err error) bool {
	if !errors.Is(err, ErrInvalidRequest) && !errors.Is(err, ErrContextOverflow) {
		return false
	}
	s := err.Error()
	if p := (*Problem)(nil); errors.As(err, &p) {
		s = p.Says
	}
	s = strings.ToLower(s)
	return strings.Contains(s, "image") && slices.ContainsFunc([]string{"exceed", "too large", "too big", "larger than", "maximum size", "max allowed", "dimensions",
		"could not process image", "represent a valid image"},
		func(words string) bool { return strings.Contains(s, words) })
}

// withGaveUp adds why retrying stopped early to a provider error.
func withGaveUp(err, gaveUp error) error {
	if err == nil || gaveUp == nil {
		return err
	}
	w, ok := gaveUp.(errRetryWait)
	if p := (*Problem)(nil); ok && !w.plan && errors.As(err, &p) {
		p.Do = "It asks to wait " + waitWords(w.wait) + ". Send it again then, or pick another model with /model."
	} else if !ok || !w.plan {
		err = errs.Errorf("%w (%s)", err, gaveUp.Error())
	}
	if ok {
		err = limitedUntil(err, w.wait)
	}
	return err
}

// limitError is a refusal whose end the provider named.
type limitError struct {
	error
	ends time.Time
}

func (e *limitError) Unwrap() error { return e.error }

func limitedUntil(err error, wait time.Duration) error {
	if wait <= 0 {
		return err
	}
	// To the next full second: earlier is too early.
	return &limitError{err, time.Now().Add(wait + time.Second - 1).Truncate(time.Second)}
}

// LimitEnds is when the limit behind err ends, zero when the provider did not
// say.
func LimitEnds(err error) time.Time {
	var l *limitError
	if errors.As(err, &l) {
		return l.ends
	}
	return time.Time{}
}

// bodyReset reads when a limit ends from an error body or event, as ChatGPT
// names it: resets_in_seconds, or resets_at in Unix time. 0: not named.
func bodyReset(body []byte, now time.Time) time.Duration {
	type reset struct {
		At float64 `json:"resets_at"`
		In float64 `json:"resets_in_seconds"`
	}
	var b struct {
		reset
		Error    reset `json:"error"`
		Response struct {
			Error reset `json:"error"`
		} `json:"response"`
	}
	_ = json.Unmarshal(body, &b) // a field of another type stays empty
	for _, r := range []reset{b.Error, b.Response.Error, b.reset} {
		in := r.In
		if in <= 0 && r.At > 0 {
			in = r.At - float64(now.UnixMilli())/1000
		}
		if in > 0 && in < 1e8 { // three years; more is another unit
			return time.Duration(in * float64(time.Second))
		}
	}
	return 0
}
