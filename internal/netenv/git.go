package netenv

import (
	"bytes"
	"encoding/pem"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jymchng/onlybash/internal/envvar"
)

// systemBundles are the files the usual systems keep their authorities in.
var systemBundles = []string{
	"/etc/ssl/certs/ca-certificates.crt",
	"/etc/pki/tls/certs/ca-bundle.crt",
	"/etc/ssl/ca-bundle.pem",
	"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem",
	"/etc/ssl/cert.pem",
}

// ExtraCA reports whether NODE_EXTRA_CA_CERTS is set.
func ExtraCA() bool { return envvar.Get(extraCA) != "" }

// Git is what git needs in its environment to reach a server as OnlyBash
// does. Files it needs are written to dir. ownCA says that git has its own
// setting for authorities, which then stays. On Windows git's authorities
// are left alone: there it is git's configuration that picks the store.
func Git(dir string, ownCA bool) []string {
	var out []string
	if _, v := proxyVar("https"); v != "" {
		out = append(out, "https_proxy="+v, "HTTPS_PROXY="+v)
		_, list := noProxy()
		hosts := []string{"localhost", "127.0.0.1", "::1"}
		for _, h := range noProxyList(list) {
			if h == "*" {
				hosts = []string{"*"} // curl knows it only alone
				break
			}
			hosts = append(hosts, strings.TrimPrefix(h, "*"))
		}
		v = strings.Join(hosts, ",")
		out = append(out, "no_proxy="+v, "NO_PROXY="+v)
	}
	if !ownCA && os.Getenv("GIT_SSL_CAINFO") == "" && runtime.GOOS != "windows" {
		if f := gitBundle(dir); f != "" {
			out = append(out, "GIT_SSL_CAINFO="+f)
		}
	}
	_, cert := first(certVars...)
	_, key := first(keyVars...)
	if cert != "" && key != "" && os.Getenv("GIT_SSL_CERT") == "" {
		// git would have to ask for a passphrase, which it may not.
		if data, err := os.ReadFile(key); err == nil && !locked(data) {
			out = append(out, "GIT_SSL_CERT="+cert, "GIT_SSL_KEY="+key)
		}
	}
	return out
}

// gitBundle writes the system's authorities and the extra ones to one file:
// git's setting replaces the system's instead of adding to them.
func gitBundle(dir string) string {
	path := envvar.Get(extraCA)
	if path == "" {
		return ""
	}
	certs, _, err := readCA(path)
	if err != nil {
		return ""
	}
	var b bytes.Buffer
	for _, f := range append([]string{os.Getenv("SSL_CERT_FILE")}, systemBundles...) {
		if data, err := os.ReadFile(f); f != "" && err == nil {
			b.Write(data)
			b.WriteByte('\n')
			break
		}
	}
	for _, c := range certs {
		_ = pem.Encode(&b, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	out := filepath.Join(dir, "onlybash-ca.pem")
	if os.WriteFile(out, b.Bytes(), 0o600) != nil {
		return ""
	}
	return out
}

// GitHint is what helps when git's message is about a proxy or a
// certificate, else "".
func GitHint(msg string) string {
	m := strings.ToLower(msg)
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(m, p) {
				return true
			}
		}
		return false
	}
	name, value := proxyVar("https")
	switch {
	case has("from proxy after connect", "connect tunnel failed", "resolve proxy", "proxy connect aborted"):
		if value == "" {
			return "The proxy is set in git's own configuration (http.proxy)."
		}
		if has(" 407") {
			return "The proxy wants another user name and password. Correct them in " + name + thenRestart
		}
		return "The proxy refuses or does not answer. Correct " + name + ", or add the host to NO_PROXY" + thenRestart
	case has("certificate required", "bad certificate", "tls fatal alert"):
		return "The server may want a client certificate. Set " + certVars[0] + " and " + keyVars[0] + " (a key without a passphrase)" + thenRestart
	case has("ssl certificate problem", "server verification failed", "certificate verification failed", "certificate verify failed"):
		if runtime.GOOS == "windows" {
			return "Give git your company's authority: git config --global http.sslCAInfo FILE"
		}
		return "If your company's network replaces certificates, set " + extraCA + " to its CA file (PEM)" + thenRestart
	}
	return ""
}
