package mcp

// OAuth for remote MCP servers (MCP 2025-06-18 authorization, built on OAuth
// 2.1 + PKCE). A server that needs a user's consent answers 401 with a
// WWW-Authenticate header naming its protected-resource metadata (RFC 9728);
// the client discovers the authorization server's metadata (RFC 8414),
// registers itself (dynamic registration, or a configured client id), runs the
// authorization-code grant with PKCE against a loopback redirect, and stores
// the token per server. Tokens live in mcp-auth.json beside the other
// credentials, mode 0600, and are never logged or printed.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

// MCPAuthFileName is the MCP OAuth token store inside the OnlyBash home.
const MCPAuthFileName = "mcp-auth.json"

// ErrSignInAgain means a stored token can no longer be refreshed: the user
// must sign in to the server again.
var ErrSignInAgain = errors.New("the MCP server session expired; sign in again (onlybash mcp login NAME, or /mcp)")

// OAuthConfig configures a server's OAuth. All fields are optional; anything
// unset is discovered from the server and its authorization server.
type OAuthConfig struct {
	// ClientID, when set, skips dynamic registration (a server that does not
	// support registration, or a pre-registered client).
	ClientID string
	// Scopes the client requests; when empty the server's metadata decides.
	Scopes Scopes
	// AuthorizeURL, TokenURL and RegistrationURL override discovery, for a
	// server whose metadata is missing or unreachable.
	AuthorizeURL    string
	TokenURL        string
	RegistrationURL string
	// CallbackPort is the port of http://localhost:PORT/callback, as it was
	// registered with the server; 0 for any.
	CallbackPort int `json:"callbackPort,omitempty"`
	// AuthServerMetadataURL is the https address of the authorization server's
	// metadata, instead of looking for it.
	AuthServerMetadataURL string `json:"authServerMetadataUrl,omitempty"`

	written string        // the server's address as in the entry (SignIn)
	secret  func() string // the client secret, "" without one
}

// OAuthToken is one server's stored token.
type OAuthToken struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	ClientID     string    `json:"client_id,omitempty"`
	// Resource is the server the token was issued for, so a token is never
	// reused for a different server.
	Resource  string    `json:"resource,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// expired reports whether the token needs refreshing (with a minute's skew).
func (t OAuthToken) expired(now time.Time) bool {
	return !t.ExpiresAt.IsZero() && now.Add(time.Minute).After(t.ExpiresAt)
}

// authStore is the mcp-auth.json file: server name → token. Writes are
// atomic; the file is 0600.
type authStore struct {
	path string
	mu   sync.Mutex
}

func newAuthStore(home string) *authStore {
	return &authStore{path: filepath.Join(home, MCPAuthFileName)}
}

type authFile struct {
	Servers map[string]OAuthToken   `json:"servers"`
	Clients map[string]storedSecret `json:"clients,omitempty"`
}

func (s *authStore) read() (authFile, error) {
	var f authFile
	data, err := disk.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return authFile{Servers: map[string]OAuthToken{}}, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return f, disk.Damaged(s.path, err, "Correct it, or delete it and sign in again with `onlybash mcp login`")
	}
	if f.Servers == nil {
		f.Servers = map[string]OAuthToken{}
	}
	return f, nil
}

func (s *authStore) write(f authFile) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return disk.Rename(tmp, s.path)
}

func (s *authStore) get(server string) (OAuthToken, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		return OAuthToken{}, false, err
	}
	t, ok := f.Servers[server]
	return t, ok, nil
}

func (s *authStore) put(server string, t OAuthToken) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	t.UpdatedAt = time.Now().UTC()
	f.Servers[server] = t
	return s.write(f)
}

func (s *authStore) delete(server string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		return false, err
	}
	_, token := f.Servers[server]
	if _, secret := f.Clients[server]; !token && !secret {
		return false, nil
	}
	delete(f.Servers, server)
	delete(f.Clients, server)
	return true, s.write(f)
}

// serverHasToken reports whether a token is stored for server (for /mcp's
// auth state), without exposing it.
func serverHasToken(home, server string) bool {
	_, ok, _ := newAuthStore(home).get(server)
	return ok
}

// ---- discovery ----

// protectedResource is the server's RFC 9728 metadata.
type protectedResource struct {
	AuthorizationServers []string `json:"authorization_servers"`
	ScopesSupported      []string `json:"scopes_supported"`
}

// authServerMeta is the authorization server's RFC 8414 metadata.
type authServerMeta struct {
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
	ScopesSupported       []string `json:"scopes_supported"`
	AuthMethods           []string `json:"token_endpoint_auth_methods_supported"`
}

// resourceMetadataURLs lists where a server's RFC 9728 metadata may live:
// the WWW-Authenticate resource_metadata it sent, the well-known path, and
// the bare origin.
func resourceMetadataURLs(serverURL, hint string) []string {
	var out []string
	if hint != "" {
		out = append(out, hint)
	}
	if u, err := url.Parse(serverURL); err == nil {
		base := u.Scheme + "://" + u.Host
		out = append(out, base+"/.well-known/oauth-protected-resource")
		out = append(out, base+"/.well-known/oauth-authorization-server")
	}
	return out
}

// discovery holds the endpoints found for a server.
type discovery struct {
	authorize, token, register string
	scopes                     []string
	methods                    []string // for a client with a secret
}

// discover finds the authorization server's endpoints for serverURL. It
// tries the RFC 9728 protected-resource metadata first, then the server's
// RFC 8414 metadata, then the unauthenticated well-known path.
func discover(ctx context.Context, client *http.Client, serverURL, hint string, cfg OAuthConfig) (discovery, error) {
	d := discovery{authorize: cfg.AuthorizeURL, token: cfg.TokenURL, register: cfg.RegistrationURL, scopes: cfg.Scopes}
	if err := cfg.check(); err != nil {
		return d, err
	}
	if at := cfg.AuthServerMetadataURL; at != "" {
		var m authServerMeta
		if err := getJSON(ctx, secureOnly(client), at, &m); err != nil {
			return d, errs.Errorf("oauth.authServerMetadataUrl: %w", err)
		}
		if d.take(&m); d.authorize == "" || d.token == "" {
			return d, errors.New("oauth.authServerMetadataUrl names no addresses to sign in at")
		}
		return d, nil
	}
	var servers []string
	for _, mu := range resourceMetadataURLs(serverURL, hint) {
		var pr protectedResource
		if getJSON(ctx, client, mu, &pr) == nil {
			servers = pr.AuthorizationServers
			if len(d.scopes) == 0 {
				d.scopes = pr.ScopesSupported
			}
			break
		}
	}
	if len(servers) == 0 {
		// No protected-resource metadata: the server itself is the AS.
		servers = []string{serverURL}
	}
	for _, as := range servers {
		asURL, err := url.Parse(as)
		if err != nil {
			continue
		}
		base := asURL.Scheme + "://" + asURL.Host
		candidates := []string{
			base + "/.well-known/oauth-authorization-server",
			base + "/.well-known/openid-configuration",
			strings.TrimRight(as, "/") + "/.well-known/oauth-authorization-server",
		}
		for _, cand := range candidates {
			var m authServerMeta
			if getJSON(ctx, client, cand, &m) != nil {
				continue
			}
			d.take(&m)
			break
		}
		if d.authorize != "" && d.token != "" {
			break
		}
	}
	if d.authorize == "" || d.token == "" {
		return d, errors.New("could not discover the server's OAuth endpoints (set auth.authorizeUrl and auth.tokenUrl)")
	}
	return d, nil
}

// take fills in what is not known yet.
func (d *discovery) take(m *authServerMeta) {
	if d.authorize == "" {
		d.authorize = m.AuthorizationEndpoint
	}
	if d.token == "" {
		d.token = m.TokenEndpoint
	}
	if d.register == "" {
		d.register = m.RegistrationEndpoint
	}
	if len(d.scopes) == 0 {
		d.scopes = m.ScopesSupported
	}
	if len(d.methods) == 0 {
		d.methods = m.AuthMethods
	}
}

func getJSON(ctx context.Context, client *http.Client, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errs.Errorf("GET %s: HTTP %d", u, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

// ---- registration ----

// registerClient dynamically registers a client (RFC 7591) and returns its
// id, or falls back to the configured id.
func registerClient(ctx context.Context, client *http.Client, d discovery, redirectURI string, cfg OAuthConfig) (string, error) {
	if cfg.ClientID != "" {
		return cfg.ClientID, nil
	}
	if d.register == "" {
		return "", errors.New("the server does not support dynamic client registration; set auth.clientId")
	}
	body := map[string]any{
		"client_name":                "OnlyBash",
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"redirect_uris":              []string{redirectURI},
	}
	if len(d.scopes) > 0 {
		body["scope"] = strings.Join(d.scopes, " ")
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.register, strings.NewReader(string(b)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		ClientID string `json:"client_id"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	if resp.StatusCode >= 300 || out.ClientID == "" {
		return "", errs.Errorf("client registration: HTTP %d", resp.StatusCode)
	}
	return out.ClientID, nil
}

// ---- PKCE + token exchange ----

// pkcePair returns a verifier and its S256 challenge.
func pkcePair() (verifier, challenge string) {
	verifier = randomString(48)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)[:n]
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
	ExpiresIn    int64  `json:"expires_in"`
	Error        string `json:"error"`
}

// exchange exchanges an authorization code for a token at tokenURL.
func exchange(ctx context.Context, client *http.Client, tokenURL, code, verifier, redirect string, who clientLogin) (OAuthToken, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirect},
		"code_verifier": {verifier},
	}
	return tokenRequest(ctx, client, tokenURL, form, who)
}

// refreshToken renews a token with its refresh token; a dead refresh token
// is ErrSignInAgain.
func refreshToken(ctx context.Context, client *http.Client, tokenURL, refresh string, who clientLogin) (OAuthToken, error) {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refresh},
	}
	tok, err := tokenRequest(ctx, client, tokenURL, form, who)
	if err != nil && errors.Is(err, errInvalidGrant) {
		return OAuthToken{}, ErrSignInAgain
	}
	return tok, err
}

var errInvalidGrant = errors.New("invalid_grant")

func tokenRequest(ctx context.Context, client *http.Client, tokenURL string, form url.Values, who clientLogin) (OAuthToken, error) {
	header, err := who.sign(tokenURL, form)
	if err != nil {
		return OAuthToken{}, err
	}
	if who.secret != "" {
		client = staying(client)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return OAuthToken{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return OAuthToken{}, err
	}
	defer resp.Body.Close()
	var tr tokenResponse
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tr)
	if resp.StatusCode != http.StatusOK || tr.AccessToken == "" {
		// Never include the body: it may carry a credential.
		if tr.Error == "invalid_grant" {
			return OAuthToken{}, errInvalidGrant
		}
		return OAuthToken{}, errs.Errorf("token endpoint: HTTP %d %s", resp.StatusCode, who.hidden(oneLine(tr.Error)))
	}
	t := OAuthToken{
		AccessToken:  tr.AccessToken,
		RefreshToken: tr.RefreshToken,
		TokenType:    tr.TokenType,
		Scope:        tr.Scope,
		ClientID:     who.id,
	}
	if tr.ExpiresIn > 0 {
		t.ExpiresAt = time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second).UTC()
	}
	return t, nil
}

// authorizationURL builds the browser URL for the code grant, including the
// RFC 8707 resource parameter (the MCP server's URL).
func authorizationURL(d discovery, clientID, redirect, challenge, state string, scopes []string, resource string) string {
	u, err := url.Parse(d.authorize)
	if err != nil {
		return d.authorize
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirect)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	if resource != "" {
		q.Set("resource", resource)
	}
	if len(scopes) > 0 {
		q.Set("scope", strings.Join(scopes, " "))
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// listenCallback opens a loopback listener for the OAuth redirect, trying
// the preferred port first and then a free one.
func listenCallback(preferred int) (net.Listener, string, error) {
	try := func(port int) (net.Listener, error) { return net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)) }
	ln, err := try(preferred)
	if err != nil {
		ln, err = try(0)
		if err != nil {
			return nil, "", err
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port
	return ln, fmt.Sprintf("http://127.0.0.1:%d/callback", port), nil
}

// oauthFlow runs the code grant: it discovers endpoints, registers, opens
// the browser (onOpen gets the URL), waits for the callback, exchanges the
// code, and returns the token bound to the server URL.
func oauthFlow(ctx context.Context, client *http.Client, serverName, serverURL string, cfg OAuthConfig, hint string, onOpen func(string)) (OAuthToken, error) {
	d, err := discover(ctx, client, serverURL, hint, cfg)
	if err != nil {
		return OAuthToken{}, err
	}
	var lns []net.Listener
	redirect := redirectAt(cfg.CallbackPort)
	if cfg.CallbackPort > 0 {
		if lns, err = listenAt(cfg.CallbackPort); err != nil {
			return OAuthToken{}, err
		}
	} else {
		var ln net.Listener
		if ln, redirect, err = listenCallback(defaultCallbackPort); err != nil {
			return OAuthToken{}, errs.Errorf("callback listener: %w", err)
		}
		lns = append(lns, ln)
	}
	for _, ln := range lns {
		defer ln.Close()
	}
	clientID, err := registerClient(ctx, client, d, redirect, cfg)
	if err != nil {
		return OAuthToken{}, err
	}
	verifier, challenge := pkcePair()
	state := randomString(24)

	authURL := authorizationURL(d, clientID, redirect, challenge, state, d.scopes, serverURL)
	// The server chose this address: it may open a page, and no program.
	if u, err := url.Parse(authURL); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return OAuthToken{}, errors.New("the server's sign-in page has no http address")
	}
	// Start serving the callback before opening the browser, or a fast
	// redirect (a test client, or the browser's own follow) would race it.
	cb, err := serveCallback(state, lns...)
	if err != nil {
		return OAuthToken{}, err
	}
	defer cb.close()
	if onOpen != nil {
		onOpen(authURL)
	}

	code, err := cb.wait(ctx)
	if err != nil {
		return OAuthToken{}, err
	}
	tok, err := exchange(ctx, client, d.token, code, verifier, redirect, d.login(clientID, cfg.clientSecret()))
	if err != nil {
		return OAuthToken{}, err
	}
	tok.Resource = serverURL
	return tok, nil
}

// defaultCallbackPort is the loopback port we prefer for the redirect.
const defaultCallbackPort = 33418

// callback is a running loopback redirect listener.
type callback struct {
	srv  *http.Server
	done chan callbackResult
}

type callbackResult struct {
	code string
	err  error
}

// serveCallback starts serving the redirect on lns and returns a handle whose
// wait blocks for the code. It is serving before it returns.
func serveCallback(state string, lns ...net.Listener) (*callback, error) {
	cb := &callback{done: make(chan callbackResult, 1)}
	var once sync.Once
	cb.srv = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		res := callbackResult{code: q.Get("code")}
		switch {
		case q.Get("state") != state:
			res = callbackResult{err: errors.New("state mismatch; start the login again")}
		case q.Get("error") != "":
			res = callbackResult{err: errs.Errorf("sign-in refused: %s", q.Get("error"))}
		case res.code == "":
			res = callbackResult{err: errors.New("callback without a code")}
		}
		if res.err != nil {
			http.Error(w, res.err.Error(), http.StatusBadRequest)
		} else {
			_, _ = io.WriteString(w, "Signed in to OnlyBash. You can close this tab.")
		}
		once.Do(func() { cb.done <- res })
	})}
	for _, ln := range lns {
		ready := make(chan struct{})
		go func() {
			close(ready)
			_ = cb.srv.Serve(ln)
		}()
		<-ready
	}
	return cb, nil
}

func (cb *callback) wait(ctx context.Context) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-cb.done:
		return res.code, res.err
	}
}

func (cb *callback) close() { _ = cb.srv.Close() }

// NewTokenSource returns a TokenSource that reads the stored token for
// server, refreshes it when it is about to expire (using the endpoints
// discovered or configured), and saves the fresh token. A refresh the
// authorization server rejects returns ErrSignInAgain, so the caller can ask
// the user to sign in rather than fail silently.
func NewTokenSource(ctx context.Context, home, server string, cfg OAuthConfig, serverURL string) TokenSource {
	store := newAuthStore(home)
	client := &http.Client{Transport: netenv.Default(), Timeout: 30 * time.Second}
	var mu sync.Mutex
	return func(ctx context.Context) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		tok, ok, err := store.get(server)
		if err != nil {
			return "", err
		}
		if !ok || tok.AccessToken == "" {
			return "", ErrSignInAgain
		}
		// An entry of the same name can be another server.
		if tok.Resource != "" && tok.Resource != serverURL && tok.Resource != cfg.written {
			return "", ErrSignInAgain
		}
		if !tok.expired(time.Now()) {
			return tok.AccessToken, nil
		}
		if tok.RefreshToken == "" {
			return "", ErrSignInAgain
		}
		tokenURL, secret := cfg.TokenURL, cfg.clientSecret()
		var d discovery
		if tokenURL == "" || secret != "" {
			var derr error
			if d, derr = discover(ctx, client, serverURL, "", cfg); derr == nil {
				tokenURL = d.token
			}
		}
		if tokenURL == "" {
			return "", ErrSignInAgain
		}
		fresh, err := refreshToken(ctx, client, tokenURL, tok.RefreshToken, d.login(tok.ClientID, secret))
		if err != nil {
			if errors.Is(err, ErrSignInAgain) {
				return "", ErrSignInAgain
			}
			return "", err
		}
		if fresh.RefreshToken == "" {
			fresh.RefreshToken = tok.RefreshToken
		}
		fresh.Resource = tok.Resource
		if fresh.ClientID == "" {
			fresh.ClientID = tok.ClientID
		}
		if err := store.put(server, fresh); err != nil {
			return "", err
		}
		return fresh.AccessToken, nil
	}
}

// Login runs the browser OAuth flow for server and stores its token,
// replacing any existing one. onOpen receives the URL to visit (it may be
// nil in a headless context; the URL is also returned in the error text if
// nothing opens it). Headless is not supported here: the daemon refreshes
// silently and a missing token asks the user to run this where a browser is.
func Login(ctx context.Context, home, server string, cfg OAuthConfig, serverURL string, onOpen func(string)) (OAuthToken, error) {
	if onOpen == nil {
		onOpen = func(u string) {
			// Best effort: try the platform opener, else leave the URL to the
			// caller (the CLI prints it).
			if err := openBrowser(u); err != nil {
				fmt.Fprintf(os.Stderr, "Open this URL to sign in:\n  %s\n", u)
			}
		}
	}
	client := &http.Client{Transport: netenv.Default(), Timeout: 120 * time.Second}
	tok, err := oauthFlow(ctx, client, server, serverURL, cfg, "", onOpen)
	if err != nil {
		return OAuthToken{}, err
	}
	if err := newAuthStore(home).put(server, tok); err != nil {
		return OAuthToken{}, err
	}
	return tok, nil
}

// Logout removes the stored token and client secret for server; it reports whether one existed.
func Logout(home, server string) (bool, error) {
	return newAuthStore(home).delete(server)
}

// HasToken reports whether a token is stored for server (for /mcp and doctor).
func HasToken(home, server string) bool { return serverHasToken(home, server) }

// HeadlessLoginParams is what a headless sign-in needs before the user acts.
type HeadlessLoginParams struct {
	AuthorizeURL string
	State        string
	// finish exchanges the pasted redirect's code for a token.
	finish func(ctx context.Context, redirectURL string) (OAuthToken, error)
}

// BeginHeadless starts a headless OAuth sign-in: it discovers endpoints,
// registers a client (with a machine-local loopback redirect the user's
// browser can reach), and returns the authorization URL to show the user.
// The user signs in on any device and pastes back the full URL their browser
// was redirected to; FinishHeadless then completes the exchange. This works
// when no browser is available (SSH, CI): the redirect target is 127.0.0.1
// on the machine the user runs OnlyBash on.
func BeginHeadless(ctx context.Context, server, serverURL string, cfg OAuthConfig) (*HeadlessLoginParams, error) {
	client := &http.Client{Transport: netenv.Default(), Timeout: 60 * time.Second}
	d, err := discover(ctx, client, serverURL, "", cfg)
	if err != nil {
		return nil, err
	}
	// A fixed loopback redirect the browser can land on; the user pastes the
	// resulting URL rather than us serving it.
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", defaultCallbackPort)
	if cfg.CallbackPort > 0 {
		redirect = redirectAt(cfg.CallbackPort)
	}
	clientID, err := registerClient(ctx, client, d, redirect, cfg)
	if err != nil {
		return nil, err
	}
	verifier, challenge := pkcePair()
	state := randomString(24)
	authURL := authorizationURL(d, clientID, redirect, challenge, state, d.scopes, serverURL)
	p := &HeadlessLoginParams{AuthorizeURL: authURL, State: state}
	p.finish = func(ctx context.Context, redirectURL string) (OAuthToken, error) {
		u, err := url.Parse(strings.TrimSpace(redirectURL))
		if err != nil {
			return OAuthToken{}, errs.Errorf("that is not a URL: %w", err)
		}
		q := u.Query()
		if q.Get("state") != state {
			return OAuthToken{}, errors.New("the pasted URL is from a different sign-in; start again")
		}
		if e := q.Get("error"); e != "" {
			return OAuthToken{}, errs.Errorf("sign-in refused: %s", e)
		}
		code := q.Get("code")
		if code == "" {
			return OAuthToken{}, errors.New("the pasted URL has no code")
		}
		tok, err := exchange(ctx, client, d.token, code, verifier, redirect, d.login(clientID, cfg.clientSecret()))
		if err != nil {
			return OAuthToken{}, err
		}
		tok.Resource = serverURL
		return tok, nil
	}
	return p, nil
}

// FinishHeadless completes a headless sign-in from the pasted redirected
// URL and stores the token.
func FinishHeadless(ctx context.Context, home, server string, p *HeadlessLoginParams, redirectURL string) (OAuthToken, error) {
	tok, err := p.finish(ctx, redirectURL)
	if err != nil {
		return OAuthToken{}, err
	}
	if err := newAuthStore(home).put(server, tok); err != nil {
		return OAuthToken{}, err
	}
	return tok, nil
}
