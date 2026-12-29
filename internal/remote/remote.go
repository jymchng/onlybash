// Package remote names, reaches and checks other OnlyBash servers (PRD-011).
//
// A remote host is declared once in user settings ("remoteHosts"); the
// registry builds one API client per host on demand and caches a handshake
// (GET /v1/runtime/info) for a minute. Tokens are resolved here and only
// here: they never reach a transcript, a prompt, a tool result or a log.
package remote

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Supported API versions of a remote host.
const (
	MinAPIVersion = 1
	MaxAPIVersion = 1
)

// Host statuses.
const (
	StatusReady        = "ready"
	StatusUnreachable  = "unreachable"
	StatusUnauthorized = "unauthorized"
	StatusIncompatible = "incompatible"
	StatusMisconfigure = "misconfigured"
)

// checkTTL is how long a handshake that passed is reused; a failed one is
// retried after failTTL, so a host that comes back is usable at once.
const (
	checkTTL = 60 * time.Second
	failTTL  = 3 * time.Second
)

// requestTimeout bounds one API call to a host (streams excepted).
const requestTimeout = 30 * time.Second

// AuthKey is the auth.json entry that holds a host's token.
func AuthKey(host string) string { return "remote:" + host }

// Check is the outcome of a host's handshake.
type Check struct {
	Status       string
	Reason       string
	Version      string
	MachineID    string
	APIVersion   int
	Capabilities []string
	At           time.Time
}

// Usable reports whether a host may be given work.
func (c Check) Usable() bool { return c.Status == StatusReady }

// Registry holds the configured hosts, their clients and handshakes.
type Registry struct {
	load    func() (map[string]config.RemoteHost, error)
	authDir string
	now     func() time.Time

	// Version is this OnlyBash's release, pinned when an SSH host may
	// install it (PRD-013).
	Version string

	// GOOS is the system OnlyBash runs on (runtime.GOOS); SSH hosts do not
	// work from every one (SSHSupported).
	GOOS string

	mu      sync.Mutex
	clients map[string]cachedClient
	checks  map[string]Check
	ssh     sshState
}

type cachedClient struct {
	cfg config.RemoteHost
	tok string
	c   *client.Client
	tr  *hostTransport // of c, shared with the proxy; nil for an SSH host (its tunnel has it)
}

// New is a registry reading hosts with load (settings "remoteHosts") and
// tokens saved by `onlybash remote login` from authDir/auth.json.
func New(load func() (map[string]config.RemoteHost, error), authDir string) *Registry {
	return &Registry{load: load, authDir: authDir, now: time.Now, GOOS: runtime.GOOS,
		clients: map[string]cachedClient{}, checks: map[string]Check{}}
}

// FromSettings is a registry over the user's settings and ~/.onlybash.
func FromSettings() *Registry {
	return New(func() (map[string]config.RemoteHost, error) {
		st, err := config.LoadSettings()
		if err != nil {
			return nil, err
		}
		return st.RemoteHosts, nil
	}, config.Home())
}

// Hosts is the configured hosts, by name.
func (r *Registry) Hosts() map[string]config.RemoteHost {
	hosts, err := r.load()
	if err != nil || hosts == nil {
		return map[string]config.RemoteHost{}
	}
	return hosts
}

// Names is the configured host names, sorted.
func (r *Registry) Names() []string {
	hosts := r.Hosts()
	names := make([]string, 0, len(hosts))
	for n := range hosts {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Config is a host's settings.
func (r *Registry) Config(name string) (config.RemoteHost, bool) {
	h, ok := r.Hosts()[name]
	return h, ok
}

// Token resolves a host's token and says where it came from: token,
// tokenEnv, tokenHelper or auth.json ("" when there is none).
func (r *Registry) Token(name string) (token, source string, err error) {
	h, ok := r.Config(name)
	if !ok {
		return "", "", errs.Errorf("no remote host %q", name)
	}
	return r.tokenFor(name, h)
}

func (r *Registry) tokenFor(name string, h config.RemoteHost) (string, string, error) {
	if h.URL == "" && h.SSH != "" {
		// The remote daemon's control key, read over SSH; memory only.
		if t := r.tunnel(name); t != nil && t.alive() {
			return t.key, "ssh", nil
		}
		return "", "ssh", nil
	}
	switch {
	case h.Token != "":
		return h.Token, "token", nil
	case h.TokenEnv != "":
		if v := strings.TrimSpace(os.Getenv(h.TokenEnv)); v != "" {
			return v, "tokenEnv", nil
		}
	}
	if h.TokenHelper != "" {
		v, err := config.RunKeyHelper(h.TokenHelper)
		if err != nil {
			return "", "tokenHelper", errs.Errorf("tokenHelper failed: %w", err)
		}
		if v != "" {
			return v, "tokenHelper", nil
		}
	}
	if r.authDir != "" {
		if c, ok, _ := auth.NewStore(r.authDir).Get(AuthKey(name)); ok && c.Key != "" {
			return c.Key, "auth.json", nil
		}
	}
	return "", "", nil
}

// ValidateURL refuses what a host URL may not be: anything but http(s),
// and plain http:// to anything but this machine.
func ValidateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || u.Host == "" {
		return nil, errs.Errorf("url %q is not an absolute http(s) URL", raw)
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLoopback(u.Hostname()) {
			return nil, errs.Errorf("plain http:// is refused for %s: use https, or an SSH tunnel to a loopback address", u.Hostname())
		}
	default:
		return nil, errs.Errorf("url %q: scheme must be https (or http for this machine)", raw)
	}
	return u, nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Client is the API client of a host, built with its token and CA bundle.
//
//go:noinline
func (r *Registry) Client(name string) (*client.Client, error) {
	return r.ClientContext(context.Background(), name)
}

// ClientContext is Client; ctx ends the wait for an SSH host to connect.
func (r *Registry) ClientContext(ctx context.Context, name string) (*client.Client, error) {
	h, ok := r.Config(name)
	if !ok {
		r.retireChanged()
		return nil, errs.Errorf("no remote host %q", name)
	}
	if h.URL == "" {
		if h.SSH != "" {
			ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
			defer cancel()
			return r.sshClient(ctx, name, h)
		}
		return nil, errs.Errorf("host %q has no url", name)
	}
	u, err := ValidateURL(h.URL)
	if err != nil {
		return nil, errs.Errorf("host %q: %w", name, err)
	}
	tok, source, err := r.tokenFor(name, h)
	if err != nil {
		return nil, errs.Errorf("host %q: %w", name, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if cc, ok := r.clients[name]; ok && reflect.DeepEqual(cc.cfg, h) && cc.tok == tok {
		return cc.c, nil
	}
	was := r.clients[name]
	// A tokenHelper may print another token each time: only then the
	// connections, which do not carry it, are kept for the next.
	tr := was.tr
	if tr == nil || !reflect.DeepEqual(was.cfg, h) || source != "tokenHelper" {
		r.dropClient(name)
		base, err := httpTransport(h)
		if err != nil {
			return nil, errs.Errorf("host %q: %w", name, err)
		}
		tr = newHostTransport(base)
	}
	hc := &http.Client{Transport: tr, Timeout: requestTimeout}
	c := client.New(u.String(), client.WithToken(tok), client.WithHTTPClient(hc), client.WithAnswerLimit(client.FollowedHost))
	r.clients[name] = cachedClient{cfg: h, tok: tok, c: c, tr: tr}
	delete(r.checks, name)
	return c, nil
}

// HTTPTransport is the transport of a host's client, for proxies. A transport
// for each request would open a connection for each one.
func (r *Registry) HTTPTransport(ctx context.Context, name string) (http.RoundTripper, error) {
	h, ok := r.Config(name)
	if !ok {
		return nil, errs.Errorf("no remote host %q", name)
	}
	if h.URL == "" && h.SSH != "" {
		return r.sshTransport(ctx, name, h)
	}
	if _, err := r.ClientContext(ctx, name); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if cc := r.clients[name]; cc.tr != nil {
		return cc.tr, nil
	}
	return nil, errs.Errorf("the settings of host %q just changed; try again", name)
}

func httpTransport(h config.RemoteHost) (http.RoundTripper, error) {
	var pool *x509.CertPool // nil: the usual authorities
	if h.CAFile != "" {
		path := h.CAFile
		if strings.HasPrefix(path, "~/") {
			home, _ := os.UserHomeDir()
			path = filepath.Join(home, path[2:])
		}
		pem, err := os.ReadFile(path)
		if err != nil {
			return nil, errs.Errorf("caFile: %w", err)
		}
		pool = x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errs.Errorf("caFile %s holds no PEM certificate", path)
		}
	}
	return netenv.New(func(tr *http.Transport) {
		if pool != nil {
			tr.TLSClientConfig.RootCAs = pool
		}
	}), nil
}

// Check runs (or reuses, for a minute) a host's handshake. fresh skips the
// cache.
func (r *Registry) Check(ctx context.Context, name string, fresh bool) Check {
	r.mu.Lock()
	if c, ok := r.checks[name]; ok && !fresh && r.now().Sub(c.At) < c.ttl() {
		r.mu.Unlock()
		return c
	}
	r.mu.Unlock()
	c := r.handshake(ctx, name)
	r.mu.Lock()
	r.checks[name] = c
	r.mu.Unlock()
	return c
}

func (c Check) ttl() time.Duration {
	if c.Usable() {
		return checkTTL
	}
	return failTTL
}

// Forget drops a host's cached client and handshake (after a login).
func (r *Registry) Forget(name string) {
	r.mu.Lock()
	r.dropClient(name)
	delete(r.checks, name)
	r.mu.Unlock()
}

func (r *Registry) handshake(ctx context.Context, name string) Check {
	out := Check{At: r.now()}
	h, ok := r.Config(name)
	if !ok {
		out.Status, out.Reason = StatusMisconfigure, "not in settings remoteHosts"
		return out
	}
	if h.URL == "" && h.SSH != "" {
		return r.sshHandshake(ctx, name, h)
	}
	c, err := r.Client(name)
	if err != nil {
		out.Status, out.Reason = StatusMisconfigure, err.Error()
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	info, err := c.RuntimeInfo(ctx)
	if err != nil {
		out.Status, out.Reason = classify(err)
		return out
	}
	return r.judge(out, info)
}

// judge is a handshake's verdict on a host's runtime info.
func (r *Registry) judge(out Check, info *client.RuntimeInfo) Check {
	out.Version, out.MachineID, out.APIVersion, out.Capabilities = short(info.Version), short(info.MachineID), info.APIVersion, info.Capabilities[:min(len(info.Capabilities), 200)]
	if info.APIVersion < MinAPIVersion || info.APIVersion > MaxAPIVersion {
		out.Status, out.Reason = StatusIncompatible, fmt.Sprintf("incompatible api_version %d (this OnlyBash speaks %d)", info.APIVersion, MaxAPIVersion)
		return out
	}
	for _, need := range []string{"sessions", "events.stream"} {
		if !has(info.Capabilities, need) {
			out.Status, out.Reason = StatusIncompatible, "missing capability "+need
			return out
		}
	}
	out.Status = StatusReady
	return out
}

func has(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// classify turns a request error into a status and reason, without the
// token.
func classify(err error) (string, string) {
	var ae *client.APIError
	if errors.As(err, &ae) {
		if ae.Status == http.StatusUnauthorized || ae.Status == http.StatusForbidden {
			return StatusUnauthorized, "unauthorized: the host refused the token"
		}
		if ae.Code == http.StatusText(ae.Status) { // no answer of the API: a proxy's page, another program
			return StatusUnreachable, fmt.Sprintf("HTTP %d, and not from OnlyBash: %s", ae.Status, firstLine(ae.Message))
		}
		return StatusUnreachable, fmt.Sprintf("HTTP %d: %s", ae.Status, ae.Message)
	}
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		return StatusUnreachable, "something else than OnlyBash answers at this address"
	}
	var ua x509.UnknownAuthorityError
	if errors.As(err, &ua) || strings.Contains(err.Error(), "certificate signed by unknown authority") {
		return StatusUnreachable, "TLS: unknown authority (set caFile)"
	}
	var ce *tls.CertificateVerificationError
	if errors.As(err, &ce) {
		return StatusUnreachable, "TLS: " + ce.Err.Error()
	}
	var known *netenv.Error
	if errors.As(err, &known) {
		return StatusUnreachable, known.What
	}
	return StatusUnreachable, netReason(err)
}

// firstLine is the start of a text that somebody else wrote.
func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return termtext.Printable(fmt.Sprintf("%.120s", s))
}

// wsaRefused is Windows' "connection refused", which it words at length.
const wsaRefused = syscall.Errno(10061)

// netReason is the short cause of a failed connection: "connection
// refused", "no such host", "timed out"; the full error otherwise.
func netReason(err error) string {
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return "no such host " + dns.Name
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "timed out"
	}
	if errors.Is(err, wsaRefused) {
		return "connection refused"
	}
	var sc *os.SyscallError
	if errors.As(err, &sc) {
		return sc.Err.Error()
	}
	return err.Error()
}

// Usable is a host's client after a handshake that passed.
func (r *Registry) Usable(ctx context.Context, name string, fresh bool) (*client.Client, Check, error) {
	chk := r.Check(ctx, name, fresh)
	if !chk.Usable() {
		return nil, chk, errs.Errorf("host %q is %s: %s", name, chk.Status, chk.Reason)
	}
	c, err := r.Client(name)
	if err != nil {
		return nil, chk, err
	}
	return c, chk, nil
}
