// Package netenv is the one place that reads how a company's network is
// reached: proxies, extra certificate authorities and a client certificate,
// from Claude Code's variables. Every HTTP client that leaves this machine
// uses its Transport, so all of them behave alike and say the same when it
// fails. Certificates are always checked: no setting switches that off.
package netenv

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jymchng/onlybash/internal/envvar"
)

const extraCA = "NODE_EXTRA_CA_CERTS"

// The client certificate's variables: OnlyBash's names, then Claude Code's,
// which are read too so that a set-up made for it works as it is.
var (
	certVars = []string{"ONLYBASH_CLIENT_CERT", "CLAUDE_CODE_CLIENT_CERT"}
	keyVars  = []string{"ONLYBASH_CLIENT_KEY", "CLAUDE_CODE_CLIENT_KEY"}
	passVars = []string{"ONLYBASH_CLIENT_KEY_PASSPHRASE", "CLAUDE_CODE_CLIENT_KEY_PASSPHRASE"}
)

// first is envvar.First; Windows does not tell https_proxy from HTTPS_PROXY.
func first(names ...string) (name, value string) {
	name, value = envvar.First(names...)
	if runtime.GOOS == "windows" {
		name = strings.ToUpper(name)
	}
	return name, value
}

// proxyVar is the proxy for a scheme and the variable that names it. The
// order for https is Claude Code's. A plain http address uses HTTP_PROXY only,
// as git and curl do: such an address is mostly a server on the own network.
func proxyVar(scheme string) (name, value string) {
	if scheme == "https" {
		return first("https_proxy", "HTTPS_PROXY", "http_proxy", "HTTP_PROXY")
	}
	return first("http_proxy", "HTTP_PROXY")
}

//go:noinline
func noProxy() (name, value string) { return first("no_proxy", "NO_PROXY") }

// parseProxy never repeats the value in its error: it may hold a password.
func parseProxy(name, value string) (*url.URL, error) {
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	u, err := url.Parse(value)
	ok := err == nil && u.Hostname() != ""
	if ok {
		switch u.Scheme {
		case "http", "https", "socks5", "socks5h":
		default:
			ok = false
		}
	}
	if !ok {
		return nil, &Error{What: name + " is not a proxy address", Do: "Write it as http://HOST:PORT or http://USER:PASSWORD@HOST:PORT, with signs such as @ or # in the password as %40 or %23" + thenRestart}
	}
	return u, nil
}

// proxyFor is the proxy a request to u goes through: nil for none. This
// computer itself is never reached through one.
func proxyFor(u *url.URL) (*url.URL, error) {
	name, value := proxyVar(u.Scheme)
	if value == "" || Loopback(u.Hostname()) {
		return nil, nil
	}
	if _, list := noProxy(); bypassed(list, u) {
		return nil, nil
	}
	return parseProxy(name, value)
}

// Loopback reports a name or address of this computer itself.
func Loopback(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	ip := net.ParseIP(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || (ip != nil && ip.IsLoopback())
}

// bypassed reports whether NO_PROXY, with commas or spaces, names u's host: *
// for all, example.com with its subdomains, .example.com and *.example.com
// for the subdomains only, an address, or a range such as 10.0.0.0/8; each
// but a range may end in :PORT.
func bypassed(list string, u *url.URL) bool {
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	addr, addrErr := netip.ParseAddr(host)
	addr = addr.Unmap()
	for _, e := range noProxyList(list) {
		e = strings.ToLower(e)
		if e == "*" {
			return true
		}
		if p, err := netip.ParsePrefix(e); err == nil {
			if addrErr == nil && p.Contains(addr) {
				return true
			}
			continue
		}
		if h, p, err := net.SplitHostPort(e); err == nil {
			if p != port {
				continue
			}
			e = h
		}
		if a, err := netip.ParseAddr(strings.Trim(e, "[]")); err == nil {
			if addrErr == nil && a.Unmap() == addr {
				return true
			}
			continue
		}
		e = strings.TrimSuffix(strings.TrimPrefix(e, "*"), ".")
		if e != "" && (host == e || strings.HasSuffix(host, "."+strings.TrimPrefix(e, "."))) {
			return true
		}
	}
	return false
}

//go:noinline
func noProxyList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
}

// Transport sends requests as the environment says. It looks at the variables
// for each request, so it does not matter whether the settings' "env" block
// was applied before or after it was made, and a replaced certificate file
// counts without a restart. The zero value is ready.
type Transport struct {
	tune func(*http.Transport)

	mu   sync.Mutex
	key  string
	base *http.Transport
}

var shared = &Transport{}

// Default is the transport all clients share, and with it their connections.
func Default() http.RoundTripper { return shared }

// New is a transport of its own with tune applied on top.
func New(tune func(*http.Transport)) *Transport { return &Transport{tune: tune} }

func (t *Transport) current() http.RoundTripper {
	std, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport // a test's
	}
	path := envvar.Get(extraCA)
	key := path
	if st, err := os.Stat(path); path != "" && err == nil {
		key = fmt.Sprint(path, st.Size(), st.ModTime().UnixNano())
	}
	_, cert := first(certVars...)
	_, ckey := first(keyVars...)
	_, pass := first(passVars...)
	key = strings.Join([]string{key, cert, ckey, pass}, "\x00")
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.base != nil && t.key == key {
		return t.base
	}
	if t.base != nil {
		t.base.CloseIdleConnections()
	}
	tr := std.Clone()
	tr.Proxy = func(r *http.Request) (*url.URL, error) { return proxyFor(r.URL) }
	tr.OnProxyConnectResponse = connectAnswer
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if path != "" {
		if certs, _, err := readCA(path); err == nil {
			pool, err := x509.SystemCertPool()
			if err != nil {
				pool = x509.NewCertPool()
			}
			for _, c := range certs {
				pool.AddCert(c)
			}
			tr.TLSClientConfig.RootCAs = pool
		}
	}
	// Called only when a server asks for a certificate.
	tr.TLSClientConfig.GetClientCertificate = func(q *tls.CertificateRequestInfo) (*tls.Certificate, error) {
		if cert != "" || ckey != "" {
			return clientCert()
		}
		if asked, ok := q.Context().Value(askedKey{}).(*atomic.Bool); ok {
			asked.Store(true)
		}
		return &tls.Certificate{}, nil
	}
	if t.tune != nil {
		t.tune(tr)
	}
	t.base, t.key = tr, key
	return tr
}

// askedKey holds whether the server asked for a client certificate and there
// was none: it may then just close the connection.
type askedKey struct{}

// RoundTrip implements http.RoundTripper.
func (t *Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	asked := new(atomic.Bool)
	resp, err := t.current().RoundTrip(r.WithContext(context.WithValue(r.Context(), askedKey{}, asked)))
	if err != nil {
		return nil, explain(r.URL, err, asked.Load())
	}
	if resp.StatusCode == http.StatusProxyAuthRequired {
		// A plain http request: the proxy answers in the server's place.
		if p, err := proxyFor(r.URL); err == nil && p != nil {
			_ = resp.Body.Close()
			name, _ := proxyVar(r.URL.Scheme)
			return nil, wantsPassword(name, p)
		}
	}
	return resp, nil
}

// CloseIdleConnections lets http.Client's method of that name work.
func (t *Transport) CloseIdleConnections() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.base != nil {
		t.base.CloseIdleConnections()
	}
}

// Setting is one network variable in use. Shown has no user name, password
// or passphrase in it.
type Setting struct{ Name, Shown string }

// InUse lists the variables that are set, under one name each.
func InUse() []Setting {
	var out []Setting
	add := func(name, shown string) {
		if shown != "" {
			out = append(out, Setting{name, shown})
		}
	}
	for _, n := range []string{"HTTPS_PROXY", "HTTP_PROXY"} {
		if name, v := first(strings.ToLower(n), n); v != "" {
			shown := "not a proxy address"
			if u, err := parseProxy(name, v); err == nil {
				shown = plainProxy(u)
				if u.User != nil {
					shown += " (with a user name)"
				}
			}
			add(n, shown)
		}
	}
	_, v := noProxy()
	add("NO_PROXY", strings.Join(noProxyList(v), ","))
	add(extraCA, envvar.Get(extraCA))
	_, v = first(certVars...)
	add(certVars[0], v)
	_, v = first(keyVars...)
	add(keyVars[0], v)
	if _, v = first(passVars...); v != "" {
		add(passVars[0], "set")
	}
	return out
}

// Problems says what is wrong with the variables that are set, without
// sending anything.
func Problems() []string {
	var out []string
	for _, n := range []string{"HTTPS_PROXY", "HTTP_PROXY"} {
		if name, v := first(strings.ToLower(n), n); v != "" {
			if _, err := parseProxy(name, v); err != nil {
				out = append(out, err.Error())
			}
		}
	}
	if path := envvar.Get(extraCA); path != "" {
		if _, bad, err := readCA(path); err != nil {
			out = append(out, extraCA+" is not used: "+err.Error())
		} else if bad > 0 {
			out = append(out, fmt.Sprintf("%s: %d of the certificates in %s cannot be read and are not used", extraCA, bad, path))
		}
	}
	_, cert := first(certVars...)
	_, key := first(keyVars...)
	if cert != "" || key != "" {
		if _, err := clientCert(); err != nil {
			out = append(out, err.Error())
		}
	}
	return out
}

// Missing names what this process sets and a daemon, whose variables are
// given as InUse showed them there, does not have or has otherwise.
func Missing(daemon map[string]string) []string {
	var out []string
	for _, s := range InUse() {
		if daemon[s.Name] != s.Shown {
			out = append(out, s.Name)
		}
	}
	return out
}

// reason is a file error without the operation and the path.
func reason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}
