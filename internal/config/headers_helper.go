package config

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/shell"
)

// headersHelper runs customHeadersHelper, as Claude Code does: a command that
// prints a JSON object of headers for the requests to the model, such as a
// token of a gateway that lives for minutes.
type headersHelper struct {
	command string
	limit   time.Duration // for one run

	mu      sync.Mutex
	headers map[string]string
	at      time.Time     // when they were printed
	expires time.Time     // of a token in them that had time left; zero for none
	failed  time.Time     // when the last run gave none
	running chan struct{} // closed when the run that goes on ends
}

const (
	headersRunLimit = 30 * time.Second
	headersMargin   = 30 * time.Second // before a token ends
	headersPause    = 10 * time.Second // after a run that failed
	maxHeadersText  = 64 << 10
)

// headerClients has a client for each command, so that requests share what
// it printed.
var headerClients sync.Map

// headersClient is the client for the active provider's requests, nil
// without a customHeadersHelper.
func (c *Config) headersClient() *http.Client {
	command := strings.TrimSpace(c.Settings().CustomHeadersHelper)
	if command == "" {
		return nil
	}
	if v, ok := headerClients.Load(command); ok {
		return v.(*http.Client)
	}
	v, _ := headerClients.LoadOrStore(command, model.ClientWithHeaders(&headersHelper{command: command, limit: headersRunLimit}))
	return v.(*http.Client)
}

func (h *headersHelper) Headers(ctx context.Context) (map[string]string, error) {
	ttl := helperTTL
	if d, ok := envvar.Millis("ONLYBASH_CUSTOM_HEADERS_HELPER_TTL_MS"); ok {
		ttl = d
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	ends := !h.expires.IsZero() && time.Until(h.expires) < headersMargin
	switch {
	case h.headers != nil && !ends && time.Since(h.at) < ttl, h.headers == nil && time.Since(h.failed) < headersPause:
		return h.headers, nil
	}
	err := h.run(ctx, h.headers != nil && !ends)
	return h.headers, err
}

func (h *headersHelper) Renewed(ctx context.Context, old map[string]string) (map[string]string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if maps.Equal(h.headers, old) { // else another request has renewed them
		if h.run(ctx, false) != nil {
			return nil, false
		}
	}
	return h.headers, !maps.Equal(h.headers, old)
}

// run runs the command, or waits for the run that goes on. With keep what
// there is stays when it fails. The error is ctx's: a request does not fail
// because the command does. h.mu is held, but not while waiting.
func (h *headersHelper) run(ctx context.Context, keep bool) error {
	if h.running == nil {
		done := make(chan struct{})
		h.running = done
		go func() {
			set, err := h.output()
			h.mu.Lock()
			defer h.mu.Unlock()
			h.running = nil
			defer close(done)
			if err != nil {
				slog.Warn("customHeadersHelper failed", "error", err.Error(), "kept", keep)
				if h.at = time.Now(); !keep { // asked again after the usual time
					h.headers, h.expires, h.failed = nil, time.Time{}, h.at
				}
				return
			}
			h.headers, h.at, h.failed, h.expires = set, time.Now(), time.Time{}, tokenEnds(set)
			if time.Until(h.expires) <= headersMargin {
				h.expires = time.Time{} // it would run for every request
			}
		}()
	}
	done := h.running
	h.mu.Unlock()
	defer h.mu.Lock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// headerNameRE is a header's name.
var headerNameRE = lazyregexp.New("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")

// output runs the command once. What it printed is in no error: it holds the
// credential.
func (h *headersHelper) output() (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), h.limit)
	defer cancel()
	cmd := shell.Native(ctx, h.command)
	if fi, err := os.Stat(h.command); err == nil && filepath.IsAbs(h.command) && !fi.IsDir() && strings.ContainsAny(h.command, " \t") {
		cmd = exec.CommandContext(ctx, h.command) // a path with blanks in it
	}
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	switch {
	case ctx.Err() != nil:
		return nil, errs.Errorf("it took over %s", h.limit)
	case err != nil:
		return nil, err
	}
	var printed map[string]*string
	if len(out) > maxHeadersText || json.Unmarshal(out, &printed) != nil || printed == nil {
		return nil, errors.New("it did not print a JSON object of strings")
	}
	set := make(map[string]string, len(printed))
	for k, v := range printed {
		low := strings.ToLower(k)
		switch {
		case v == nil:
			return nil, errors.New("it did not print a JSON object of strings")
		case !headerNameRE.MatchString(k) || strings.ContainsAny(*v, "\r\n\x00"):
			return nil, errors.New("it printed what cannot be a header")
		case low == "authorization" || low == "host" || low == "x-api-key" || strings.HasPrefix(low, "if-") || strings.HasPrefix(low, "anthropic-"):
			return nil, errs.Errorf("it may not set the header %s", k)
		}
		set[k] = *v
	}
	return set, nil
}

// tokenEnds is when the first JSON Web Token among the headers ends; zero
// when there is none.
func tokenEnds(set map[string]string) (first time.Time) {
	for _, v := range set {
		for _, word := range strings.Fields(v) {
			parts := strings.Split(word, ".")
			if len(parts) != 3 {
				continue
			}
			var claims struct {
				Exp float64 `json:"exp"`
			}
			raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
			if err != nil || json.Unmarshal(raw, &claims) != nil || claims.Exp <= 0 || claims.Exp > 1<<40 {
				continue
			}
			if at := time.Unix(int64(claims.Exp), 0); first.IsZero() || at.Before(first) {
				first = at
			}
		}
	}
	return first
}
