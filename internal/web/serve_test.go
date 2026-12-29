package web

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// serve starts another server in front of l's daemon.
func (l *lab) serve(o Options) (addr string, ended chan error) {
	l.t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		l.t.Fatal(err)
	}
	o.Reach.Addr, o.API, o.Devices, o.Page = ln.Addr().String(), l.api, l.devices, http.NotFoundHandler()
	ctx, cancel := context.WithCancel(context.Background())
	l.t.Cleanup(cancel)
	ended = make(chan error, 1)
	go func() { ended <- New(o).Serve(ctx, ln) }()
	return o.Reach.Addr, ended
}

// With its own certificate it serves https only, and streams work there too.
func TestOverTLS(t *testing.T) {
	l := newLab(t, nil)
	hs := httptest.NewTLSServer(http.NotFoundHandler()) // for its certificate
	defer hs.Close()
	addr, _ := l.serve(Options{Reach: Reach{Cert: hs.Certificate()}, TLS: hs.TLS.Clone()})
	l.url = "https://" + addr
	b := l.stranger()
	roots := x509.NewCertPool()
	roots.AddCert(hs.Certificate())
	tr := b.hc.Transport.(*http.Transport)
	tr.TLSClientConfig = hs.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.TLSClientConfig.RootCAs, tr.ForceAttemptHTTP2 = roots, true
	code, err := l.devices.NewCode()
	if err != nil {
		t.Fatal(err)
	}
	resp := b.open("POST", "/web/sign-in", map[string]string{"code": code}, nil)
	resp.Body.Close()
	if c := resp.Header.Get("Set-Cookie"); resp.StatusCode != 200 || !strings.Contains(c, "Secure") {
		t.Fatalf("%d, %q", resp.StatusCode, c)
	}
	if st, _ := b.do("GET", "/web/me", nil, func(r *http.Request) { r.Header.Set("Origin", "http://"+addr) }); st != 403 {
		t.Errorf("a page without TLS: %d", st)
	}
	if resp, err := http.Get("http://" + addr + "/"); err == nil {
		if resp.Body.Close(); resp.StatusCode == 200 {
			t.Error("it answers without TLS")
		}
	}
}

func TestServeEndsWhenForbidden(t *testing.T) {
	old := watchEvery
	watchEvery = 10 * time.Millisecond
	t.Cleanup(func() { watchEvery = old })
	l := newLab(t, nil)
	why := errors.New("switched off")
	_, ended := l.serve(Options{Allowed: func() error { return why }})
	select {
	case err := <-ended:
		if !errors.Is(err, why) {
			t.Errorf("%v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it still runs")
	}
}

type anywhere struct{ net.Listener }

func (anywhere) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4zero, Port: 1} }

// Whatever the name in --addr led to, nothing is served in the clear to others.
func TestServeRefusesAnOpenAddress(t *testing.T) {
	if err := New(Options{Reach: Reach{Addr: "localhost:1"}}).Serve(t.Context(), anywhere{}); err == nil {
		t.Error("it served")
	}
}

func TestHowItIsReached(t *testing.T) {
	for want, s := range map[string]Served{
		"from this computer only":            {Listen: "127.0.0.1:1"},
		"from other computers too, over TLS": {Listen: "0.0.0.0:1", TLS: true},
		"through the proxy on this computer": {Listen: "localhost:1", Proxy: true},
		"through the proxy; it listens at 0.0.0.0:1 without TLS, so only the proxy should reach that": {Listen: "0.0.0.0:1", Proxy: true},
	} {
		if got := s.How(); got != want {
			t.Errorf("%+v: %q", s, got)
		}
	}
}

// Whether a server runs is asked where it listens, with the name it answers to.
func TestRunning(t *testing.T) {
	l := newLab(t, nil)
	hs := httptest.NewTLSServer(http.NotFoundHandler())
	defer hs.Close()
	tls, _ := l.serve(Options{Reach: Reach{Cert: hs.Certificate()}, TLS: hs.TLS.Clone()})
	proxied, _ := l.serve(Options{Reach: Reach{Proxy: "ui.example"}})
	for _, s := range []Served{
		{Address: "https://ui.example", Listen: proxied, Proxy: true},
		{Address: "https://example.com", Listen: tls, TLS: true},
		{Address: "http://127.0.0.1", Listen: hs.Listener.Addr().String()}, // another program
	} {
		if err := l.devices.Serving(s); err != nil {
			t.Fatal(err)
		}
	}
	got, err := l.devices.Running(t.Context())
	if err != nil || len(got) != 2 || got[0].Listen != tls || got[1].Listen != proxied {
		t.Errorf("%+v, %v", got, err)
	}
}
