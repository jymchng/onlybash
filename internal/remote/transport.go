package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

// hostTransport carries all requests to a host while its connection and
// settings stay the same, so they share a few connections. Retired, it ends
// what is under way and takes nothing more: who still holds it asks the
// registry again.
type hostTransport struct {
	base    http.RoundTripper
	retired context.Context
	cancel  context.CancelFunc
	// doubt: a request failed or an event stream ended, so the daemon there may
	// have made way for another version.
	doubt atomic.Bool
}

func newHostTransport(base http.RoundTripper) *hostTransport {
	t := &hostTransport{base: base}
	t.retired, t.cancel = context.WithCancel(context.Background())
	return t
}

func (t *hostTransport) retire() {
	if t != nil {
		t.cancel()
		t.CloseIdleConnections()
	}
}

// CloseIdleConnections lets http.Client's method of that name work.
//
//go:noinline
func (t *hostTransport) CloseIdleConnections() {
	if c, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// RoundTrip implements http.RoundTripper.
func (t *hostTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if t.retired.Err() != nil {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, errors.New("the connection to the host was replaced; try again")
	}
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(t.retired, cancel)
	done := func() {
		stop()
		cancel()
		if t.retired.Err() != nil {
			t.CloseIdleConnections()
		}
	}
	resp, err := t.base.RoundTrip(r.WithContext(ctx))
	if err != nil {
		if r.Context().Err() == nil {
			t.doubt.Store(true)
		}
		done()
		return nil, err
	}
	if to := resp.Header.Get("Location"); to != "" && resp.StatusCode/100 == 3 {
		// Followed, it would turn a request for the host into one to this
		// computer, with this daemon's token: the proxy hands answers on.
		_ = resp.Body.Close()
		done()
		return nil, &netenv.Error{What: fmt.Sprintf("the host answers with a redirect to %.200q, which is not followed", to), Do: "If it has moved, set its url to the new address"}
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		resp.Body = streamBody{resp.Body, r.Context(), &t.doubt}
	}
	resp.Body = endBody{resp.Body, done}
	watchStream(resp, cancel)
	return resp, nil
}

// streamBody notes that a stream ended from the other side.
type streamBody struct {
	io.ReadCloser
	ctx   context.Context
	doubt *atomic.Bool
}

func (b streamBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && b.ctx.Err() == nil {
		b.doubt.Store(true)
	}
	return n, err
}

// Revive finds a host's daemon again after a sign that it is gone, before a
// request is lost on it: a daemon reached over SSH has another port, and is
// started, when it switched to another version or ended while idle (card #501).
func (r *Registry) Revive(ctx context.Context, name string) error {
	t := r.tunnel(name)
	if t == nil || !t.tr.doubt.Load() {
		return nil
	}
	one := r.hostLock(name + "\x00revive") // the host's own lock is for the handshake
	select {
	case one <- struct{}{}:
		defer func() { <-one }()
	case <-ctx.Done():
		return ctx.Err()
	}
	h, ok := r.Config(name)
	if t = r.tunnel(name); !ok || t == nil || !t.tr.doubt.Load() {
		return nil // another request did it
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if chk := r.sshHandshake(ctx, name, h); chk.Status == StatusUnreachable {
		return errs.Errorf("host %q: %s", name, chk.Reason)
	}
	t.tr.doubt.Store(false)
	return nil
}

type endBody struct {
	io.ReadCloser
	done func()
}

func (b endBody) Close() error {
	defer b.done()
	return b.ReadCloser.Close()
}

// dropClient forgets a host's client and retires its transport; r.mu is held.
//
//go:noinline
func (r *Registry) dropClient(name string) {
	r.clients[name].tr.retire()
	delete(r.clients, name)
}

// retireChanged ends the connections to hosts that were removed or changed in
// the settings, also when nobody asks for them again. Settings that cannot be
// read change nothing.
func (r *Registry) retireChanged() {
	hosts, err := r.load()
	if err != nil {
		return
	}
	same := func(name string, was config.RemoteHost, tok string) bool {
		h, ok := hosts[name]
		if !ok || !reflect.DeepEqual(h, was) {
			return false
		}
		if h.TokenHelper != "" {
			return true
		}
		now, _, err := r.tokenFor(name, h)
		return err != nil || now == tok
	}
	r.mu.Lock()
	for name, cc := range r.clients {
		if cc.tr != nil && !same(name, cc.cfg, cc.tok) {
			r.dropClient(name)
		}
	}
	r.mu.Unlock()
	r.ssh.mu.Lock()
	gone := map[string]*sshTunnel{}
	for name, t := range r.ssh.tunnels {
		if h, ok := hosts[name]; !ok || h.URL != "" || !sameHost(t.cfg, h) {
			gone[name] = t
		}
	}
	r.ssh.mu.Unlock()
	for name, t := range gone {
		r.dropTunnel(name, t)
		r.exitMaster(t.cfg)
	}
}
