package client

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// WithRecover names how to get a server back that is gone: the per-user
// daemon's, which starts the next one after a crash. A request that found
// nobody listening was never sent, so it goes to the new server; one that was
// cut off may have been carried out, so it is not sent again.
func WithRecover(fn func(ctx context.Context) (string, error)) Option {
	return func(c *Client) { c.recover = fn }
}

type noRecovery struct{}

// WithoutRecovery is ctx for a request that must not start a server that is
// gone: the client itself is being ended, perhaps together with the daemon.
//
//go:noinline
func WithoutRecovery(ctx context.Context) context.Context {
	return context.WithValue(ctx, noRecovery{}, true)
}

// GoneError says, for the person, why the server is gone.
type GoneError struct{ Err error }

func (e *GoneError) Error() string { return e.Err.Error() }
func (e *GoneError) Unwrap() error { return e.Err }

var errCutOff = errors.New("the OnlyBash daemon ended before it answered. What you sent may have arrived: look at the conversation before you send it again")

var errStopped = errors.New("the OnlyBash daemon is not running")

var errLost = errors.New("the OnlyBash daemon does not know this turn: it ended before it could save it, or the conversation was deleted. Send it again; `onlybash doctor` names the log of a crash")

// recoverPause is how long a failed recovery stands, so that the client's
// polls do not start one failing daemon after another.
const recoverPause = 3 * time.Second

// recovering is the transport of a client WithRecover.
type recovering struct {
	_    [0]func()
	next http.RoundTripper
	c    *Client

	mu     sync.Mutex
	failed time.Time
	err    error
}

func (t *recovering) RoundTrip(req *http.Request) (*http.Response, error) {
	next := t.next
	if next == nil {
		next = http.DefaultTransport
	}
	resp, err := next.RoundTrip(req)
	if err == nil || req.Context().Err() != nil {
		return resp, err
	}
	var op *net.OpError
	if cut := errors.As(err, &op) || errors.Is(err, io.EOF); cut && !dialled(err) {
		if req.Method != http.MethodGet {
			return nil, &GoneError{errCutOff}
		}
		if resp, err = next.RoundTrip(req); err == nil { // reading twice is safe
			return resp, nil
		}
	}
	if !dialled(err) {
		return nil, err
	}
	if req.Context().Value(noRecovery{}) != nil {
		return nil, &GoneError{errStopped}
	}
	u, rerr := t.find(req.Context(), req.URL.Scheme+"://"+req.URL.Host)
	if rerr != nil {
		return nil, &GoneError{rerr}
	}
	again := req.Clone(req.Context())
	again.URL.Scheme, again.URL.Host, again.Host = u.Scheme, u.Host, ""
	if req.GetBody != nil {
		if again.Body, err = req.GetBody(); err != nil {
			return nil, err
		}
	} else if req.Body != nil && req.Body != http.NoBody {
		return nil, err
	}
	return next.RoundTrip(again)
}

// dialled reports that nobody listened, so nothing was sent.
func dialled(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// find returns the server's address after the one at old went away.
func (t *recovering) find(ctx context.Context, old string) (*url.URL, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if now := t.c.rootURL(); now != old {
		return url.Parse(now) // another request has found it
	}
	if t.err != nil && time.Since(t.failed) < recoverPause {
		return nil, t.err
	}
	addr, err := t.c.recover(ctx)
	if t.err = err; err != nil {
		t.failed = time.Now()
		if ctx.Err() != nil {
			t.err = nil // this request gave up, not the server
		}
		return nil, err
	}
	t.c.Rebind(addr)
	return url.Parse(addr)
}

func (c *Client) rootURL() string {
	c.loc.mu.RLock()
	defer c.loc.mu.RUnlock()
	return c.loc.url
}

// sendOnce is hc.Do with a GoneError as it is, without the request's address
// in front of it.
func sendOnce(hc *http.Client, req *http.Request) (*http.Response, error) {
	resp, err := hc.Do(req)
	var gone *GoneError
	if errors.As(err, &gone) {
		return nil, gone
	}
	return resp, err
}
