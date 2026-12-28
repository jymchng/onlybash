package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// A sign-in with a client that the person registered with the server: a fixed
// port for the answer, a client secret, and the address of the metadata.

// storedSecret is a client secret in mcp-auth.json. For is what it was given
// for (secretFor): an entry of the same name at another place never gets it.
type storedSecret struct {
	Secret string `json:"client_secret"`
	For    string `json:"for"`
}

// secretFor is the entry that a client secret belongs to: the server, the
// client, and every address of its own that the sign-in could go to.
func (c *ServerConfig) secretFor() string {
	var o OAuthConfig
	if c.OAuth != nil {
		o = *c.OAuth
	}
	b, _ := json.Marshal([]string{c.URL, o.ClientID, o.AuthorizeURL, o.TokenURL, o.RegistrationURL, o.AuthServerMetadataURL})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// SignIn is how to sign in to the server called name: the entry's "oauth" and
// the client secret that was stored for it. c is the entry as it is written,
// with its ${VAR}.
func (c *ServerConfig) SignIn(home, name string) OAuthConfig {
	var o OAuthConfig
	if c.OAuth != nil {
		o = *c.OAuth
	}
	written := *c
	o.written = c.URL
	o.secret = func() string {
		s, _ := newAuthStore(home).secret(name)
		if s.For != written.secretFor() {
			return ""
		}
		return s.Secret
	}
	return o
}

func (o *OAuthConfig) clientSecret() string {
	if o.secret == nil {
		return ""
	}
	return o.secret()
}

// StoreClientSecret keeps the client secret of the entry called name beside
// the tokens, in the place of an earlier one. "" forgets that of this entry.
func StoreClientSecret(home, name string, c *ServerConfig, secret string) error {
	store := newAuthStore(home)
	store.mu.Lock()
	defer store.mu.Unlock()
	f, err := store.read()
	if err != nil {
		return err
	}
	old, had := f.Clients[name]
	switch {
	case secret != "":
		if f.Clients == nil {
			f.Clients = map[string]storedSecret{}
		}
		f.Clients[name] = storedSecret{Secret: secret, For: c.secretFor()}
	case had && old.For == c.secretFor():
		delete(f.Clients, name)
	default:
		return nil
	}
	return store.write(f)
}

// HasClientSecret reports whether a client secret is stored for the entry.
func HasClientSecret(home, name string, c *ServerConfig) bool {
	o := c.SignIn(home, name)
	return o.clientSecret() != ""
}

func (s *authStore) secret(server string) (storedSecret, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	return f.Clients[server], err
}

// check says what is wrong with the entry's "oauth".
func (o *OAuthConfig) check() error {
	if o.CallbackPort < 0 || o.CallbackPort > 65535 {
		return errs.Errorf("oauth.callbackPort %d is no port (1 to 65535)", o.CallbackPort)
	}
	if o.AuthServerMetadataURL != "" && !isHTTPS(o.AuthServerMetadataURL) {
		return errs.Errorf("oauth.authServerMetadataUrl must be an https address")
	}
	return nil
}

func isHTTPS(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

// clientLogin is what the token address is told of the client.
type clientLogin struct {
	id, secret string
	basic      bool // in the Authorization header, not in the form
}

// login is how the client c shows who it is, by what the metadata says.
func (d *discovery) login(id, secret string) clientLogin {
	// Without a word of the server it is the header (RFC 8414).
	return clientLogin{id: id, secret: secret, basic: len(d.methods) == 0 || slices.Contains(d.methods, "client_secret_basic")}
}

// sign puts the login into a request to the token address.
func (l *clientLogin) sign(tokenURL string, form url.Values) (header string, err error) {
	if l.secret == "" {
		form.Set("client_id", l.id)
		return "", nil
	}
	if u, err := url.Parse(tokenURL); err != nil || u.Scheme != "https" && !onThisMachine(u.Hostname()) {
		return "", errs.Errorf("the client secret is only sent to an https address, and the server's token address is none")
	}
	if !l.basic {
		form.Set("client_id", l.id)
		form.Set("client_secret", l.secret)
		return "", nil
	}
	r := &http.Request{Header: http.Header{}}
	r.SetBasicAuth(url.QueryEscape(l.id), url.QueryEscape(l.secret)) // RFC 6749, 2.3.1
	return r.Header.Get("Authorization"), nil
}

func onThisMachine(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// staying is client, but one that follows no redirect: what it sends is for
// one address only.
func staying(client *http.Client) *http.Client {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// secureOnly is client, but one that follows a redirect only to https.
func secureOnly(client *http.Client) *http.Client {
	c := *client
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) >= 10 {
			return errs.Errorf("it leads to an address without https")
		}
		return nil
	}
	return &c
}

// hidden takes the secret out of what a server said.
func (l *clientLogin) hidden(text string) string {
	if l.secret == "" {
		return text
	}
	return strings.ReplaceAll(strings.ReplaceAll(text, l.secret, hiddenValue), url.QueryEscape(l.secret), hiddenValue)
}

// redirectAt is where the browser brings the answer on a fixed port, as it is
// registered with the server.
func redirectAt(port int) string { return fmt.Sprintf("http://localhost:%d/callback", port) }

// listenAt opens the port that the answer of the sign-in has to come to, for
// both addresses that a browser can take localhost for. A program that has one
// of them would get the answer.
func listenAt(port int) (out []net.Listener, err error) {
	for _, host := range []string{"127.0.0.1", "::1"} {
		ln, problem := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if problem == nil {
			out = append(out, ln)
			continue
		}
		if other, err := net.Listen("tcp", net.JoinHostPort(host, "0")); err != nil {
			continue // this machine has no such address
		} else {
			_ = other.Close()
		}
		err = errs.Errorf("the sign-in's answer comes to port %d (oauth.callbackPort), which cannot be opened here: end the program that uses it, then sign in again: %w", port, problem)
	}
	if err == nil && len(out) == 0 {
		err = errs.Errorf("this machine has no address for the sign-in's answer")
	}
	if err != nil {
		for _, ln := range out {
			_ = ln.Close()
		}
		return nil, err
	}
	return out, nil
}

// signedInAt reports whether the token stored under name is for one of the
// addresses: an entry of the same name can be another server.
func (m *Manager) signedInAt(name string, addresses ...string) bool {
	t, ok, _ := newAuthStore(m.home()).get(name)
	return ok && (t.Resource == "" || slices.Contains(addresses, t.Resource))
}

// Written is c for a settings file or a person: "oauth" with the names and
// forms that the documentation has, and without what is not set.
func (c *ServerConfig) Written() any {
	if c.OAuth == nil {
		return c
	}
	o := map[string]any{}
	for name, v := range map[string]string{"clientId": c.OAuth.ClientID, "scopes": strings.Join(c.OAuth.Scopes, " "), "authorizeUrl": c.OAuth.AuthorizeURL,
		"tokenUrl": c.OAuth.TokenURL, "registrationUrl": c.OAuth.RegistrationURL, "authServerMetadataUrl": c.OAuth.AuthServerMetadataURL} {
		if v != "" {
			o[name] = v
		}
	}
	if c.OAuth.CallbackPort != 0 {
		o["callbackPort"] = c.OAuth.CallbackPort
	}
	type plain ServerConfig
	return struct {
		plain
		OAuth map[string]any `json:"oauth"`
	}{plain(*c), o}
}
