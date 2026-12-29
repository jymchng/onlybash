// Package client is a typed HTTP client for the OnlyBash Agent API.
//
// It is used by the terminal client and the CLI. Every method is
// context-aware and decodes the API's standard error envelope into *APIError.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

// APIError is a non-2xx response from the OnlyBash API.
type APIError struct {
	_         [0]func()
	Status    int    `json:"status"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
	// RetryAfterMS is a refusal's suggested wait (daemon_handover).
	RetryAfterMS int `json:"retry_after_ms,omitempty"`
	// Usage is what a failed compaction had already used; nil when nothing,
	// or when the server is too old to say.
	Usage *CompactUsage `json:"usage,omitempty"`
}

// IsDaemonHandover reports a refusal from a daemon that is switching to a
// newer build (PRD-052).
func IsDaemonHandover(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == "daemon_handover"
}

// Reconnects reports a client of the per-user daemon, which it can start and
// follow, and not of a server elsewhere: one of the settings' hosts is reached
// through that daemon, and is elsewhere all the same.
func (c *Client) Reconnects() bool { return c.reconnect != nil && c.RemoteHost() == "" }

// Error implements error.
func (e *APIError) Error() string {
	if e.RequestID != "" {
		return fmt.Sprintf("%s: %s (status %d, request %s)", e.Code, e.Message, e.Status, e.RequestID)
	}
	return fmt.Sprintf("%s: %s (status %d)", e.Code, e.Message, e.Status)
}

// IsNotFound reports whether the error is a 404.
//
//go:noinline
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

// IsConflict reports whether the error is a 409.
//
//go:noinline
func IsConflict(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict
}

// Option configures a Client.
type Option func(*Client)

// WithToken sets the bearer token.
//
//go:noinline
func WithToken(token string) Option { return func(c *Client) { c.token = token } }

// WithReconnect names how to find the server again (the per-user daemon's
// connect, which starts it when none runs). With it a daemon_handover
// refusal is retried, after reconnecting, until the next daemon answers
// (PRD-052), and Reconnect rebinds the client.
func WithReconnect(fn func(ctx context.Context) (string, error)) Option {
	return func(c *Client) { c.reconnect = fn }
}

// InsideTurn says that a turn of the server waits for this client: a
// daemon_handover refusal is returned at once, as the server hands over only
// after that turn.
func InsideTurn() Option { return func(c *Client) { c.insideTurn = true } }

// HandoverRetryLimit bounds how long a request waits out a handover.
var HandoverRetryLimit = 35 * time.Minute

// WithHTTPClient overrides the underlying HTTP client. Its Timeout holds for
// every request, whatever the caller's context says.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) { c.http, c.strict = hc, true }
}

// Client talks to an OnlyBash server.
type Client struct {
	recover   func(ctx context.Context) (string, error)
	loc       *baseLoc
	prefix    string
	token     string
	http      *http.Client
	strict    bool // http is the caller's: its limit is no default
	reconnect func(ctx context.Context) (string, error)
	terminal  string
	limit     AnswerLimit // of what a host sends, zero for the server here

	insideTurn bool
}

// AsTerminal is a copy of the client whose requests name the terminal they
// come from, which tells the server that it is still there: see
// StreamNotifications' "terminal" and "viewing".
func (c *Client) AsTerminal(id string) *Client {
	cp := *c
	cp.terminal = id
	return &cp
}

func (c *Client) setTerminal(req *http.Request) {
	if c.terminal != "" {
		calls.SetHeader(req.Header, "X-OnlyBash-Terminal", c.terminal)
	}
}

// baseLoc is the server's address, shared by a client and its Rebase
// copies so a rebind moves them all.
type baseLoc struct {
	mu     sync.RWMutex
	url    string
	unsure map[[32]byte]unsureKey // submit.go
}

// New builds a client for the given base URL (e.g. http://localhost:8080).
func New(baseURL string, opts ...Option) *Client {
	c := &Client{
		loc:  &baseLoc{url: strings.TrimRight(baseURL, "/")},
		http: &http.Client{Transport: transportFor(baseURL), Timeout: 60 * time.Second},
	}
	for _, o := range opts {
		o(c)
	}
	if c.recover != nil {
		hc := *c.http
		hc.Transport = &recovering{next: hc.Transport, c: c}
		c.http = &hc
	}
	return c
}

// local reaches this computer itself: no proxy and no client certificate,
// whatever the environment says.
var local = sync.OnceValue(func() http.RoundTripper {
	std, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport // a test's
	}
	tr := std.Clone()
	tr.Proxy = nil
	return tr
})

func transportFor(baseURL string) http.RoundTripper {
	if u, err := url.Parse(baseURL); err == nil && netenv.Loopback(u.Hostname()) {
		return local()
	}
	return netenv.Default()
}

// BaseURL returns the base URL requests go to.
func (c *Client) BaseURL() string {
	c.loc.mu.RLock()
	defer c.loc.mu.RUnlock()
	return c.loc.url + c.prefix
}

// Rebind points the client, and every Rebase copy of it, at another
// server (a restarted daemon on a new port).
func (c *Client) Rebind(baseURL string) {
	c.loc.mu.Lock()
	c.loc.url = strings.TrimRight(baseURL, "/")
	c.loc.mu.Unlock()
}

// Reconnect finds the server again through WithReconnect's function and
// rebinds the client to it. Without one it does nothing.
func (c *Client) Reconnect(ctx context.Context) error {
	if c.reconnect == nil {
		return nil
	}
	u, err := c.reconnect(ctx)
	if err != nil {
		return err
	}
	c.Rebind(u)
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	return c.doKeyed(ctx, method, path, "", body, out)
}

// doKeyed is do with an Idempotency-Key, unless key is empty.
func (c *Client) doKeyed(ctx context.Context, method, path, key string, body, out any) error {
	var raw []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		raw = b
	}
	deadline := time.Now().Add(HandoverRetryLimit)
	for {
		err := c.doOnce(ctx, method, path, key, raw, body != nil, out)
		if c.insideTurn && IsDaemonHandover(err) {
			return errs.Errorf("the daemon starts nothing new until its running turns have ended, because another version of OnlyBash takes over then. This command is part of a turn, so waiting would hold up both: run it again after the turn: %w", err)
		}
		if c.reconnect == nil || !IsDaemonHandover(err) || time.Now().After(deadline) {
			return err
		}
		// The daemon is draining for a newer build: wait, reconnect (which
		// starts the next daemon once the old one exits) and retry. The
		// refusal came before any effect, so the retry is safe.
		var apiErr *APIError
		errors.As(err, &apiErr)
		wait := time.Duration(max(apiErr.RetryAfterMS, 250)) * time.Millisecond
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
		_ = c.Reconnect(ctx)
	}
}

// patient is the HTTP client for a request. Its own limit is for callers that
// name none: one that gives a request longer, as for a summary of the
// conversation, waits as long as it said.
func (c *Client) patient(ctx context.Context) *http.Client {
	if until, ok := ctx.Deadline(); !ok || c.strict || c.http.Timeout <= 0 || time.Until(until) <= c.http.Timeout {
		return c.http
	}
	hc := *c.http
	hc.Timeout = 0
	return &hc
}

func (c *Client) doOnce(ctx context.Context, method, path, key string, raw []byte, hasBody bool, out any) error {
	var rdr io.Reader
	if hasBody {
		rdr = bytes.NewReader(raw)
	}
	body := hasBody
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL()+path, rdr)
	if err != nil {
		return err
	}
	if body {
		calls.SetHeader(req.Header, "Content-Type", "application/json")
	}
	calls.SetHeader(req.Header, "Accept", "application/json")
	if key != "" {
		calls.SetHeader(req.Header, "Idempotency-Key", key)
	}
	sayProgram(req)
	c.setTerminal(req)
	if c.token != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+c.token)
	}
	start := time.Now()
	resp, err := roundTrip(c.patient(ctx), req)
	if err != nil {
		debugf("api", "%s %s: %v", method, path, err)
		return err
	}
	defer resp.Body.Close()
	debugf("api", "%s %s → %d in %d ms", method, path, resp.StatusCode, time.Since(start).Milliseconds())

	if resp.StatusCode >= 400 {
		return decodeError(resp)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if read, ok := out.(func(io.Reader) error); ok {
		if err := read(c.answer(resp.Body)); err != nil {
			return errs.Errorf("decode %s %s: %w", method, path, err)
		}
		return nil
	}
	if err := json.NewDecoder(c.answer(resp.Body)).Decode(out); err != nil && !errors.Is(err, io.EOF) {
		return errs.Errorf("decode %s %s: %w", method, path, err)
	}
	return nil
}

func decodeError(resp *http.Response) error {
	var envelope struct {
		Error struct {
			Code         string `json:"code"`
			Message      string `json:"message"`
			RequestID    string `json:"request_id"`
			RetryAfterMS int    `json:"retry_after_ms"`

			Usage *CompactUsage `json:"usage"`
		} `json:"error"`
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = json.Unmarshal(body, &envelope)
	e := &APIError{Status: resp.StatusCode}
	if envelope.Error.Code != "" {
		e.Code = envelope.Error.Code
		e.Message = shortMessage(envelope.Error.Message)
		e.RequestID = envelope.Error.RequestID
		e.RetryAfterMS = envelope.Error.RetryAfterMS
		e.Usage = envelope.Error.Usage
	} else {
		e.Code = http.StatusText(resp.StatusCode)
		e.Message = shortMessage(strings.TrimSpace(string(body)))
		if e.Message == "" {
			e.Message = http.StatusText(resp.StatusCode)
		}
	}
	return e
}

// shortMessage bounds what a server says about an error: it goes into logs,
// into the records of sessions and to the model.
func shortMessage(s string) string {
	const most = 8 << 10
	if len(s) <= most {
		return s
	}
	return strings.ToValidUTF8(s[:most], "") + "…"
}

func query(values map[string]string) string {
	if len(values) == 0 {
		return ""
	}
	q := url.Values{}
	for k, v := range values {
		if v != "" {
			q.Set(k, v)
		}
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

func itoa(n int) string { return strconv.Itoa(n) }
