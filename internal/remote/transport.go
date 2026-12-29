package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"

	"github.com/jymchng/onlybash/internal/config"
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
	resp.Body = endBody{resp.Body, done}
	return resp, nil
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
