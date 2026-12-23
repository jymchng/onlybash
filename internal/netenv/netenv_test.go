package netenv

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// clean takes the machine's own variables away.
func clean(t *testing.T) {
	t.Helper()
	names := []string{"https_proxy", "HTTPS_PROXY", "http_proxy", "HTTP_PROXY", "no_proxy", "NO_PROXY", extraCA, "GIT_SSL_CAINFO", "GIT_SSL_CERT"}
	for _, n := range append(append(append(names, certVars...), keyVars...), passVars...) {
		t.Setenv(n, "")
	}
}

func TestProxyFor(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		url  string
		want string
	}{
		{map[string]string{"HTTPS_PROXY": "http://p:1"}, "https://api.test/v1", "http://p:1"},
		{map[string]string{"HTTPS_PROXY": "p:1"}, "https://api.test", "http://p:1"},
		{map[string]string{"HTTP_PROXY": "http://p:1"}, "https://api.test", "http://p:1"},
		{map[string]string{"HTTPS_PROXY": "http://p:1"}, "http://api.test", ""},
		{map[string]string{"HTTPS_PROXY": "http://p:1"}, "https://127.0.0.1:9", ""},
		{map[string]string{"HTTPS_PROXY": "http://p:1"}, "https://localhost:9", ""},
		{map[string]string{"HTTPS_PROXY": "http://p:1"}, "https://[::1]:9", ""},
		{map[string]string{"HTTPS_PROXY": "http://p:1", "NO_PROXY": "a.test b.test"}, "https://x.b.test", ""},
		{map[string]string{"HTTPS_PROXY": "http://p:1", "NO_PROXY": "a.test,b.test"}, "https://b.test", ""},
		{map[string]string{"HTTPS_PROXY": "http://p:1", "NO_PROXY": "b.test"}, "https://ab.test", "http://p:1"},
		{map[string]string{"HTTPS_PROXY": "http://p:1", "NO_PROXY": "*.b.test"}, "https://x.b.test", ""},
		{map[string]string{"HTTPS_PROXY": "http://p:1", "NO_PROXY": ".b.test"}, "https://b.test", "http://p:1"},
		{map[string]string{"HTTPS_PROXY": "http://p:1", "NO_PROXY": "b.test:8443"}, "https://b.test", "http://p:1"},
		{map[string]string{"HTTPS_PROXY": "http://p:1", "NO_PROXY": "b.test:443"}, "https://b.test", ""},
		{map[string]string{"HTTPS_PROXY": "http://p:1", "NO_PROXY": "10.0.0.0/8"}, "https://10.2.3.4", ""},
		{map[string]string{"HTTPS_PROXY": "http://p:1", "NO_PROXY": "10.2.3.4"}, "https://10.2.3.5", "http://p:1"},
		{map[string]string{"HTTPS_PROXY": "http://p:1", "NO_PROXY": "*"}, "https://b.test", ""},
	} {
		clean(t)
		for k, v := range c.env {
			t.Setenv(k, v)
		}
		u, _ := url.Parse(c.url)
		got, err := proxyFor(u)
		s := ""
		if got != nil {
			s = got.String()
		}
		if err != nil || s != c.want {
			t.Errorf("%v %s: %q, %v; want %q", c.env, c.url, s, err, c.want)
		}
	}
}

func TestBadProxyNamesTheVariableNotTheValue(t *testing.T) {
	clean(t)
	for _, v := range []string{"http://me:hunter2@pro xy:1", "http://me:hunt%er2@p:1", "ftp://me:hunter2@p:1", "http://"} {
		t.Setenv("HTTPS_PROXY", v)
		_, err := (&http.Client{Transport: Default()}).Get("https://api.test/")
		if err == nil || !strings.Contains(err.Error(), "HTTPS_PROXY is not a proxy address") || strings.Contains(err.Error(), "hunt") {
			t.Errorf("%v", err)
		}
		if p := Problems(); len(p) != 1 || strings.Contains(p[0], "hunt") {
			t.Errorf("problems %v", p)
		}
		if s := InUse(); len(s) != 1 || strings.Contains(s[0].Shown, "hunt") {
			t.Errorf("shown %v", s)
		}
	}
}

// pki is an authority with a server certificate for api.test and a client
// certificate, as files.
type pki struct {
	ca, cert, key string
	server        tls.Certificate
	pool          *x509.CertPool
}

func newPKI(t *testing.T) pki {
	t.Helper()
	dir := t.TempDir()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	file := func(name, typ string, der []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	leaf := func(serial int64, use x509.ExtKeyUsage) (string, string) {
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		c := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "leaf"}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
			DNSNames: []string{"api.test"}, ExtKeyUsage: []x509.ExtKeyUsage{use}}
		der, err := x509.CreateCertificate(rand.Reader, c, ca, &k.PublicKey, caKey)
		if err != nil {
			t.Fatal(err)
		}
		kd, _ := x509.MarshalPKCS8PrivateKey(k)
		n := string(rune('a' + serial))
		return file(n+".pem", "CERTIFICATE", der), file(n+".key", "PRIVATE KEY", kd)
	}
	p := pki{ca: file("ca.pem", "CERTIFICATE", caDER), pool: x509.NewCertPool()}
	parsed, _ := x509.ParseCertificate(caDER)
	p.pool.AddCert(parsed)
	sc, sk := leaf(2, x509.ExtKeyUsageServerAuth)
	if p.server, err = tls.LoadX509KeyPair(sc, sk); err != nil {
		t.Fatal(err)
	}
	p.cert, p.key = leaf(3, x509.ExtKeyUsageClientAuth)
	return p
}

// server answers for api.test, behind proxy.
func (p pki) serve(t *testing.T, wantCert bool) *httptest.Server {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") }))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{Certificates: []tls.Certificate{p.server}, ClientCAs: p.pool}
	if wantCert {
		s.TLS.ClientAuth = tls.RequireAndVerifyClientCert
	}
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}

// proxy sends every CONNECT to target; login is "user:password" or "".
func proxy(t *testing.T, target, login string, status int) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if login != "" && r.Header.Get("Proxy-Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte(login)) {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		up, err := net.Dial("tcp", target)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		c, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { _, _ = io.Copy(up, c); _ = up.Close() }()
		go func() { _, _ = io.Copy(c, up); _ = c.Close() }()
	}))
	t.Cleanup(s.Close)
	return s
}

func get(t *testing.T, u string) (string, error) {
	t.Helper()
	tr := New(nil)
	defer tr.CloseIdleConnections()
	resp, err := (&http.Client{Transport: tr, Timeout: 20 * time.Second}).Get(u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

func wantErr(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("%q lacks %q", err, p)
		}
	}
	for _, s := range []string{"hunter2", "someone"} {
		if strings.Contains(err.Error(), s) {
			t.Errorf("%q shows %q", err, s)
		}
	}
}

func TestThroughAProxy(t *testing.T) {
	clean(t)
	p := newPKI(t)
	target := p.serve(t, false).Listener.Addr().String()
	open, closed := proxy(t, target, "", 0), proxy(t, target, "someone:hunter2", 0)
	at := func(s *httptest.Server, login string) string { return "http://" + login + s.Listener.Addr().String() }

	t.Setenv("HTTPS_PROXY", at(open, ""))
	_, err := get(t, "https://api.test/")
	wantErr(t, err, "certificate of api.test is not trusted", "set NODE_EXTRA_CA_CERTS")

	t.Setenv(extraCA, filepath.Join(t.TempDir(), "none.pem"))
	_, err = get(t, "https://api.test/")
	wantErr(t, err, "NODE_EXTRA_CA_CERTS is not used", "none.pem")

	t.Setenv(extraCA, p.ca)
	if b, err := get(t, "https://api.test/"); err != nil || b != "hello" {
		t.Fatal(b, err)
	}
	t.Setenv("HTTPS_PROXY", at(closed, "someone:hunter2@"))
	if b, err := get(t, "https://api.test/"); err != nil || b != "hello" {
		t.Fatal(b, err)
	}
	t.Setenv("HTTPS_PROXY", at(closed, ""))
	_, err = get(t, "https://api.test/")
	wantErr(t, err, "wants a user name and password (HTTP 407)", "HTTPS_PROXY as http://USER:PASSWORD@")
	t.Setenv("HTTPS_PROXY", at(closed, "someone:hunter2x@"))
	_, err = get(t, "https://api.test/")
	wantErr(t, err, "refuses the user name or password", "Correct them in HTTPS_PROXY")

	// A plain http address: the proxy answers in the server's place.
	t.Setenv("HTTP_PROXY", at(closed, "someone:hunter2x@"))
	_, err = get(t, "http://api.test/")
	wantErr(t, err, "refuses the user name or password", "HTTP_PROXY")

	t.Setenv("HTTPS_PROXY", at(proxy(t, target, "", http.StatusForbidden), ""))
	_, err = get(t, "https://api.test/")
	wantErr(t, err, "does not let api.test through (HTTP 403", "NO_PROXY")

	open.Close()
	t.Setenv("HTTPS_PROXY", at(open, "someone:hunter2@"))
	_, err = get(t, "https://api.test/")
	wantErr(t, err, "does not answer", "Correct HTTPS_PROXY")
}

func TestClientCertificate(t *testing.T) {
	clean(t)
	p := newPKI(t)
	t.Setenv("HTTPS_PROXY", proxy(t, p.serve(t, true).Listener.Addr().String(), "", 0).URL)
	t.Setenv(extraCA, p.ca)

	_, err := get(t, "https://api.test/")
	wantErr(t, err, "api.test wants a client certificate", "ONLYBASH_CLIENT_CERT and ONLYBASH_CLIENT_KEY")

	t.Setenv("CLAUDE_CODE_CLIENT_CERT", p.cert)
	_, err = get(t, "https://api.test/")
	wantErr(t, err, "CLAUDE_CODE_CLIENT_CERT is set without a key")

	t.Setenv("CLAUDE_CODE_CLIENT_KEY", p.key)
	if b, err := get(t, "https://api.test/"); err != nil || b != "hello" {
		t.Fatal(b, err)
	}
	t.Setenv("ONLYBASH_CLIENT_KEY", p.key+".gone") // OnlyBash's own name wins
	_, err = get(t, "https://api.test/")
	wantErr(t, err, ".gone cannot be read", "ONLYBASH_CLIENT_KEY")
}

// lockedKey was written with: openssl ecparam -genkey | openssl pkcs8 -topk8
const lockedKey = `-----BEGIN ENCRYPTED PRIVATE KEY-----
MIH0MF8GCSqGSIb3DQEFDTBSMDEGCSqGSIb3DQEFDDAkBBDWNmGGbqjrljScPnke
ySviAgIIADAMBggqhkiG9w0CCQUAMB0GCWCGSAFlAwQBKgQQSSNPpxvgfjYC9VkP
nvhH7wSBkKCd6c+B7yR3gjO+W4MyRIArvYDH1UMWrtF7Ix4AAhIjfxcuSkECLDgh
kaHJ5dUTV8MXr+onCHAqfpE97b+YlHHuOcnMrH08C/wL/DVA3NlzVZME47FKk4y+
HcVJkq0MHHZySqMj0O71AeF80KPbM/5LSNhpmo3hjptXp0N6i6ZDgLvQ/GzOY4Vz
tBrgDjja0A==
-----END ENCRYPTED PRIVATE KEY-----
`

func TestLockedKey(t *testing.T) {
	if _, err := unlock([]byte(lockedKey), ""); err == nil {
		t.Error("no passphrase")
	}
	if _, err := unlock([]byte(lockedKey), "wrong"); err == nil {
		t.Error("wrong passphrase")
	}
	out, err := unlock([]byte(lockedKey), "sesame")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := pem.Decode(out)
	if _, err := x509.ParsePKCS8PrivateKey(b.Bytes); err != nil {
		t.Fatal(err)
	}
}

func TestMissingComparesWithTheDaemon(t *testing.T) {
	clean(t)
	t.Setenv("HTTPS_PROXY", "http://someone:hunter2@p:1")
	if got := Missing(map[string]string{}); len(got) != 1 || got[0] != "HTTPS_PROXY" {
		t.Error(got)
	}
	d := map[string]string{"NO_PROXY": "x"}
	for _, s := range InUse() {
		if strings.Contains(s.Shown, "hunter2") || strings.Contains(s.Shown, "someone") {
			t.Error(s)
		}
		d[s.Name] = s.Shown
	}
	if got := Missing(d); len(got) != 0 {
		t.Error(got)
	}
}

func TestGitBundleHoldsBoth(t *testing.T) {
	clean(t)
	system, extra := newPKI(t), newPKI(t)
	t.Setenv("SSL_CERT_FILE", system.ca)
	t.Setenv(extraCA, extra.ca)
	data, err := os.ReadFile(gitBundle(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{system.ca, extra.ca} {
		want, _ := os.ReadFile(f)
		if !bytes.Contains(data, want) {
			t.Errorf("the bundle lacks %s", f)
		}
	}
	if got := Git(t.TempDir(), true); len(got) != 0 {
		t.Errorf("git's own setting is replaced: %v", got)
	}
}

// git's own words, from builds with OpenSSL and with GnuTLS.
func TestGitHint(t *testing.T) {
	clean(t)
	t.Setenv("HTTPS_PROXY", "http://someone:hunter2@p:1")
	for msg, want := range map[string]string{
		"Received HTTP code 407 from proxy after CONNECT":                 "HTTPS_PROXY",
		"CONNECT tunnel failed, response 403":                             "NO_PROXY",
		"SSL certificate problem: unable to get local issuer certificate": "authorit|sslCAInfo|NODE_EXTRA_CA_CERTS",
		"server verification failed: certificate signer not trusted.":     "authorit|sslCAInfo|NODE_EXTRA_CA_CERTS",
		"GnuTLS recv error (-12): A TLS fatal alert has been received.":   "ONLYBASH_CLIENT_CERT",
		"fatal: repository 'https://git.test/x.git/' not found":           "",
	} {
		got := GitHint(msg)
		ok := got == "" && want == ""
		for _, w := range strings.Split(want, "|") {
			ok = ok || w != "" && strings.Contains(got, w)
		}
		if !ok || strings.Contains(got, "hunter2") {
			t.Errorf("%s: %q", msg, got)
		}
	}
}
