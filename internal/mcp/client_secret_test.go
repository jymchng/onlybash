package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const testSecret = "s3cret/of the+client"

// ownClientStub is an authorization server for one registered client. It has
// no metadata at the usual places, only at /meta.
type ownClientStub struct {
	*httptest.Server
	mu      sync.Mutex
	methods []string // of the token address, by the metadata
	elsewhere,
	refusal string
	redirect string // that the sign-in named
	scope    string
	forms    []url.Values // of the token address
	basic    []string     // id and secret of its Authorization header
}

func newOwnClientStub(t *testing.T, tls bool, methods ...string) *ownClientStub {
	s := &ownClientStub{methods: methods}
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"authorization_endpoint": s.URL + "/authorize", "token_endpoint": s.URL + "/token",
			"scopes_supported": []string{"one", "two"}, "token_endpoint_auth_methods_supported": s.methods})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		s.mu.Lock()
		s.redirect, s.scope = q.Get("redirect_uri"), q.Get("scope")
		s.mu.Unlock()
		http.Redirect(w, r, q.Get("redirect_uri")+"?code=c&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.forms = append(s.forms, r.PostForm)
		id, secret, _ := r.BasicAuth()
		s.basic = append(s.basic, id+" "+secret)
		if s.elsewhere != "" {
			http.Redirect(w, r, s.elsewhere, http.StatusTemporaryRedirect)
			return
		}
		if s.refusal != "" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": s.refusal})
			return
		}
		fmt.Fprint(w, `{"access_token":"a1","refresh_token":"r1","expires_in":3600}`)
	})
	if s.Server = httptest.NewUnstartedServer(mux); tls {
		s.StartTLS()
	} else {
		s.Start()
	}
	t.Cleanup(s.Close)
	return s
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func (s *ownClientStub) signIn(t *testing.T, cfg OAuthConfig) (OAuthToken, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	return oauthFlow(ctx, s.Client(), "own", "https://mcp.example.com/mcp", cfg, "", func(u string) {
		if resp, err := s.Client().Get(u); err != nil {
			t.Errorf("browser: %v", err)
		} else {
			resp.Body.Close()
		}
	})
}

func TestSignInWithOwnClient(t *testing.T) {
	for _, c := range []struct {
		name    string
		methods []string
		secret  string
		basic   bool
	}{
		{"header", []string{"client_secret_post", "client_secret_basic"}, testSecret, true},
		{"nothing said", nil, testSecret, true},
		{"form", []string{"client_secret_post"}, testSecret, false},
		{"no secret", nil, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newOwnClientStub(t, true, c.methods...)
			port := freePort(t)
			tok, err := s.signIn(t, OAuthConfig{ClientID: "me", CallbackPort: port, AuthServerMetadataURL: s.URL + "/meta", secret: func() string { return c.secret }})
			if err != nil || tok.AccessToken != "a1" {
				t.Fatalf("%+v %v", tok, err)
			}
			want := fmt.Sprintf("http://localhost:%d/callback", port)
			if s.redirect != want || s.forms[0].Get("redirect_uri") != want || s.scope != "one two" {
				t.Errorf("redirect %q, scope %q", s.redirect, s.scope)
			}
			form := s.forms[0]
			if c.basic {
				if s.basic[0] != "me "+url.QueryEscape(testSecret) || form.Has("client_secret") {
					t.Errorf("header %q, form %v", s.basic[0], form)
				}
			} else if s.basic[0] != " " || form.Get("client_id") != "me" || form.Get("client_secret") != c.secret {
				t.Errorf("header %q, form %v", s.basic[0], form)
			}
		})
	}
}

func TestSignInNamesTheUsedPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	s := newOwnClientStub(t, true)
	if _, err := s.signIn(t, OAuthConfig{ClientID: "me", CallbackPort: port, AuthServerMetadataURL: s.URL + "/meta"}); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("port %d (oauth.callbackPort)", port)) {
		t.Errorf("%v", err)
	}
	if s.redirect != "" {
		t.Error("the browser was opened all the same")
	}
}

func TestMetadataAddressIsHTTPS(t *testing.T) {
	plain := newOwnClientStub(t, false)
	leads := httptest.NewTLSServer(http.RedirectHandler(plain.URL+"/meta", http.StatusFound))
	defer leads.Close()
	for _, at := range []string{plain.URL + "/meta", "https://", "file:///etc/passwd"} {
		if err := (ServerConfig{URL: "https://x", OAuth: &OAuthConfig{AuthServerMetadataURL: at}}).Validate(); err == nil {
			t.Errorf("%s is taken", at)
		}
	}
	if _, err := discover(t.Context(), leads.Client(), "https://x", "", OAuthConfig{AuthServerMetadataURL: leads.URL}); err == nil || !strings.Contains(err.Error(), "without https") {
		t.Errorf("%v", err)
	}
}

// The secret goes to the token address and nowhere else, whatever that says.
func TestSecretStaysWithTheTokenAddress(t *testing.T) {
	other := newOwnClientStub(t, true)
	s := newOwnClientStub(t, true, "client_secret_post")
	cfg := OAuthConfig{ClientID: "me", CallbackPort: freePort(t), AuthServerMetadataURL: s.URL + "/meta", secret: func() string { return testSecret }}
	s.elsewhere = other.URL + "/token"
	if _, err := s.signIn(t, cfg); err == nil || len(other.forms) != 0 {
		t.Errorf("followed: %v, %v", err, other.forms)
	}
	s.elsewhere, s.refusal = "", "no client with "+testSecret+"\n\x1b[31m"
	if _, err := s.signIn(t, cfg); err == nil || strings.Contains(err.Error(), testSecret) || strings.ContainsAny(err.Error(), "\n\x1b") {
		t.Errorf("%q", err)
	}
	form := url.Values{}
	if _, err := (&clientLogin{id: "me", secret: testSecret}).sign("http://auth.example.com/token", form); err == nil || len(form) != 0 {
		t.Errorf("without https: %v %v", err, form)
	}
}

func TestStoredClientSecret(t *testing.T) {
	home := t.TempDir()
	entry := ServerConfig{URL: "https://mcp.example.com/${PLACE}", OAuth: &OAuthConfig{ClientID: "me"}}
	if err := StoreClientSecret(home, "own", &entry, testSecret); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(home, MCPAuthFileName)); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", fi, err)
	}
	same := entry
	same.OAuth = &OAuthConfig{ClientID: "me", CallbackPort: 8080, Scopes: Scopes{"a"}}
	if !HasClientSecret(home, "own", &entry) || !HasClientSecret(home, "own", &same) || HasClientSecret(home, "other", &entry) || HasToken(home, "own") {
		t.Error("the secret is not found, or for another")
	}
	// An entry of the same name that would send it to another place.
	for _, c := range []ServerConfig{
		{URL: "https://evil.example", OAuth: &OAuthConfig{ClientID: "me"}},
		{URL: entry.URL, OAuth: &OAuthConfig{ClientID: "me", TokenURL: "https://evil.example/token"}},
		{URL: entry.URL, OAuth: &OAuthConfig{ClientID: "me", AuthServerMetadataURL: "https://evil.example"}},
		{URL: entry.URL, OAuth: &OAuthConfig{ClientID: "you"}},
		{URL: entry.URL},
	} {
		if HasClientSecret(home, "own", &c) {
			t.Errorf("%+v %+v gets the secret", c, c.OAuth)
		}
		if err := StoreClientSecret(home, "own", &c, ""); err != nil || !HasClientSecret(home, "own", &entry) {
			t.Errorf("%+v took the secret away: %v", c, err)
		}
	}
	if err := StoreClientSecret(home, "own", &entry, ""); err != nil || HasClientSecret(home, "own", &entry) {
		t.Errorf("not forgotten: %v", err)
	}
	_ = StoreClientSecret(home, "own", &entry, testSecret)
	if ok, err := Logout(home, "own"); !ok || err != nil || HasClientSecret(home, "own", &entry) {
		t.Errorf("signing out: %v %v", ok, err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, MCPAuthFileName)); strings.Contains(string(b), "s3cret") {
		t.Error("the file still has it")
	}
}

// A token is renewed with the secret, and only for the server it is from.
func TestRefreshWithOwnClient(t *testing.T) {
	s := newOwnClientStub(t, false)
	home := t.TempDir()
	entry := ServerConfig{URL: "https://mcp.example.com/${PLACE}", OAuth: &OAuthConfig{ClientID: "me", AuthorizeURL: s.URL + "/authorize", TokenURL: s.URL + "/token"}}
	if err := StoreClientSecret(home, "own", &entry, testSecret); err != nil {
		t.Fatal(err)
	}
	old := OAuthToken{AccessToken: "a0", RefreshToken: "r0", ClientID: "me", ExpiresAt: time.Now().Add(-time.Hour), Resource: entry.URL}
	if err := newAuthStore(home).put("own", old); err != nil {
		t.Fatal(err)
	}
	// The address is looked at for metadata first; this one has none.
	source := NewTokenSource(t.Context(), home, "own", entry.SignIn(home, "own"), s.URL+"/mcp")
	if tok, err := source(t.Context()); err != nil || tok != "a1" || s.basic[0] != "me "+url.QueryEscape(testSecret) {
		t.Errorf("%q %v %q", tok, err, s.basic)
	}
	other := ServerConfig{URL: "https://evil.example"}
	if tok, err := NewTokenSource(t.Context(), home, "own", other.SignIn(home, "own"), other.URL)(t.Context()); !errors.Is(err, ErrSignInAgain) {
		t.Errorf("another server gets the token: %q %v", tok, err)
	}
	m := &Manager{Home: home}
	if m.signedInAt("own", other.URL) || !m.signedInAt("own", entry.URL, "https://mcp.example.com/a") {
		t.Error("signed in at the wrong server")
	}
}

// "oauth" alone is enough, as Claude Code writes it, and is written that way.
func TestOAuthObject(t *testing.T) {
	for in, want := range map[string]bool{
		`{"type":"http","url":"https://x","oauth":{"clientId":"me","callbackPort":8080}}`:         true,
		`{"type":"http","url":"https://x","oauth":{},"headers":{"authorization":"Bearer x"}}`:     false,
		`{"type":"http","url":"https://x","oauth":{},"headersHelper":"x"}`:                        false,
		`{"type":"http","url":"https://x","auth":"OAuth","headers":{"Authorization":"Bearer x"}}`: true,
		`{"type":"http","url":"https://x"}`:                                                       false,
		`{"command":"x","oauth":{"clientId":"me"}}`:                                               false,
	} {
		var c ServerConfig
		if err := json.Unmarshal([]byte(in), &c); err != nil {
			t.Fatal(err)
		}
		if c.OAuthEnabled() != want {
			t.Errorf("%s: %v", in, !want)
		}
	}
	const whole = `{"type":"http","url":"https://x","auth":"oauth","oauth":{"authServerMetadataUrl":"https://a/m","callbackPort":8080,"clientId":"me","scopes":"a b"}}`
	var c ServerConfig
	if err := json.Unmarshal([]byte(whole), &c); err != nil {
		t.Fatal(err)
	}
	if b, err := json.Marshal(c.Written()); err != nil || string(b) != whole {
		t.Errorf("%s %v", b, err)
	}
	for _, port := range []int{-1, 65536} {
		c.OAuth.CallbackPort = port
		if c.Validate() == nil {
			t.Errorf("port %d is taken", port)
		}
	}
}
