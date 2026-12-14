package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// oauthStub is a minimal authorization + resource server that checks PKCE and
// issues a short-lived token, so the whole flow can be tested offline.
type oauthStub struct {
	mu           sync.Mutex
	clientID     string
	code         string
	verifier     string // the challenge's expected verifier
	issued       int
	refreshed    int
	failRefresh  bool
	redirectURI  string
	srv          *httptest.Server
	authorizeURL string
}

func newOAuthStub(t *testing.T) *oauthStub {
	t.Helper()
	s := &oauthStub{clientID: "dyn-client", code: "the-code"}
	mux := http.NewServeMux()
	s.srv = httptest.NewServer(mux)
	base := s.srv.URL

	// RFC 9728 protected-resource metadata names this server as the AS.
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"authorization_servers": []string{base}, "scopes_supported": []string{"read", "write"}})
	})
	// RFC 8414 authorization-server metadata.
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"authorization_endpoint": base + "/authorize",
			"token_endpoint":         base + "/token",
			"registration_endpoint":  base + "/register",
			"scopes_supported":       []string{"read", "write"},
		})
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			RedirectURIs []string `json:"redirect_uris"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		if len(body.RedirectURIs) > 0 {
			s.redirectURI = body.RedirectURIs[0]
		}
		s.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"client_id": s.clientID})
	})
	// /authorize immediately redirects to the loopback callback with a code
	// and the state, as a browser would after consent.
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != s.clientID || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
			http.Error(w, "bad authorize request", http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.verifier = q.Get("code_challenge")
		redirect := q.Get("redirect_uri")
		s.mu.Unlock()
		to := redirect + "?code=" + url.QueryEscape(s.code) + "&state=" + url.QueryEscape(q.Get("state"))
		http.Redirect(w, r, to, http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			if r.Form.Get("code") != s.code {
				json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			verifier := r.Form.Get("code_verifier")
			sum := sha256.Sum256([]byte(verifier))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != s.verifier {
				json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": "pkce mismatch"})
				return
			}
			s.mu.Lock()
			s.issued++
			s.mu.Unlock()
			json.NewEncoder(w).Encode(map[string]any{
				"access_token": "access-1", "refresh_token": "refresh-1", "token_type": "Bearer",
				"expires_in": 3600, "scope": "read write",
			})
		case "refresh_token":
			s.mu.Lock()
			fail := s.failRefresh
			if !fail {
				s.refreshed++
			}
			s.mu.Unlock()
			if fail {
				json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			if r.Form.Get("refresh_token") != "refresh-1" {
				json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"access_token": "access-2", "token_type": "Bearer", "expires_in": 3600,
			})
		}
	})
	s.authorizeURL = base
	return s
}

func (s *oauthStub) close() { s.srv.Close() }

// TestOAuthFlowExchangesAndStores: the browser flow registers, authorizes
// with PKCE, exchanges the code, and stores a token bound to the server.
func TestOAuthFlowExchangesAndStores(t *testing.T) {
	t.Parallel()
	stub := newOAuthStub(t)
	defer stub.close()
	home := t.TempDir()

	var opened string
	tok, err := Login(context.Background(), home, "remote", OAuthConfig{}, stub.authorizeURL, func(u string) {
		opened = u
		// Act as the browser: fetch the authorize URL, which redirects to the
		// loopback callback the flow is serving.
		resp, err := http.Get(u)
		if err != nil {
			t.Errorf("browser GET: %v", err)
			return
		}
		resp.Body.Close()
	})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if opened == "" || !strings.Contains(opened, "code_challenge=") || !strings.Contains(opened, "resource=") {
		t.Fatalf("authorize URL missing PKCE/resource: %s", opened)
	}
	if tok.AccessToken != "access-1" || tok.Resource != stub.authorizeURL {
		t.Fatalf("token %+v", tok)
	}
	if stub.issued != 1 {
		t.Fatalf("issued %d, want 1", stub.issued)
	}
	// Stored 0600 and reusable.
	if !HasToken(home, "remote") {
		t.Fatal("token not stored")
	}
	src := NewTokenSource(context.Background(), home, "remote", OAuthConfig{TokenURL: stub.srv.URL + "/token"}, stub.authorizeURL)
	got, err := src(context.Background())
	if err != nil || got != "access-1" {
		t.Fatalf("source = %q, %v", got, err)
	}
	// Logout clears it.
	if ok, _ := Logout(home, "remote"); !ok || HasToken(home, "remote") {
		t.Fatal("logout did not clear the token")
	}
}

// TestOAuthRefresh: an expired token refreshes silently; a rejected refresh
// returns ErrSignInAgain rather than failing quietly.
func TestOAuthRefresh(t *testing.T) {
	t.Parallel()
	stub := newOAuthStub(t)
	defer stub.close()
	home := t.TempDir()
	store := newAuthStore(home)
	// A token expiring immediately, with a refresh token.
	if err := store.put("remote", OAuthToken{
		AccessToken: "old", RefreshToken: "refresh-1", ClientID: "dyn-client",
		ExpiresAt: time.Now().Add(-time.Minute), Resource: stub.authorizeURL,
	}); err != nil {
		t.Fatal(err)
	}
	src := NewTokenSource(context.Background(), home, "remote", OAuthConfig{TokenURL: stub.srv.URL + "/token"}, stub.authorizeURL)
	got, err := src(context.Background())
	if err != nil || got != "access-2" {
		t.Fatalf("refresh = %q, %v", got, err)
	}
	if stub.refreshed != 1 {
		t.Fatalf("refreshed %d", stub.refreshed)
	}
	// The saved token now holds the refreshed access token.
	saved, _, _ := store.get("remote")
	if saved.AccessToken != "access-2" || saved.RefreshToken != "refresh-1" {
		t.Fatalf("saved %+v", saved)
	}
	// A rejected refresh asks for sign-in again.
	stub.mu.Lock()
	stub.failRefresh = true
	stub.mu.Unlock()
	store.put("remote", OAuthToken{AccessToken: "old2", RefreshToken: "refresh-1", ClientID: "dyn-client",
		ExpiresAt: time.Now().Add(-time.Minute), Resource: stub.authorizeURL})
	if _, err := src(context.Background()); !errors.Is(err, ErrSignInAgain) {
		t.Fatalf("want ErrSignInAgain, got %v", err)
	}
}

// TestOAuthServerConnects: a server with auth oauth sends the stored bearer
// token on its requests.
func TestOAuthServerConnects(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	var gotAuth string
	var mu sync.Mutex
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth = r.Header.Get("Authorization")
		mu.Unlock()
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		res, _ := handle(req.Method, req.Params)
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	})
	home := t.TempDir()
	if err := newAuthStore(home).put("remote", OAuthToken{AccessToken: "stored-token", ExpiresAt: time.Now().Add(time.Hour), Resource: srv.URL}); err != nil {
		t.Fatal(err)
	}
	m := &Manager{ClientVersion: "test", Home: home, Timeout: 5 * time.Second}
	defer m.Close()
	e := Entry{Name: "remote", Config: ServerConfig{Type: "http", URL: srv.URL, Auth: "oauth"}}
	tools, st := m.Tools(context.Background(), []Entry{e}, "")
	if st[0].State != StateConnected || len(tools) != 2 {
		t.Fatalf("state %+v tools %d", st, len(tools))
	}
	mu.Lock()
	defer mu.Unlock()
	if gotAuth != "Bearer stored-token" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
}

// TestHeadlessLoginPaste: the headless flow builds the URL, and finishes from
// the pasted redirected URL (the code + state a browser would return).
func TestHeadlessLoginPaste(t *testing.T) {
	t.Parallel()
	stub := newOAuthStub(t)
	defer stub.close()
	home := t.TempDir()
	p, err := BeginHeadless(context.Background(), "remote", stub.authorizeURL, OAuthConfig{})
	if err != nil {
		t.Fatalf("BeginHeadless: %v", err)
	}
	if !strings.Contains(p.AuthorizeURL, "code_challenge=") || !strings.Contains(p.AuthorizeURL, "resource=") {
		t.Fatalf("authorize URL: %s", p.AuthorizeURL)
	}
	// Simulate the browser: follow the authorize URL; it redirects to the
	// loopback callback carrying code and state. Don't actually hit the
	// loopback (nothing is listening in headless mode): read the Location.
	noRedir := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noRedir.Get(p.AuthorizeURL)
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if loc == "" {
		t.Fatal("no redirect location")
	}
	tok, err := FinishHeadless(context.Background(), home, "remote", p, loc)
	if err != nil {
		t.Fatalf("FinishHeadless: %v", err)
	}
	if tok.AccessToken != "access-1" || !HasToken(home, "remote") {
		t.Fatalf("token %+v stored=%v", tok, HasToken(home, "remote"))
	}
	// A pasted URL from another flow is refused.
	p2, _ := BeginHeadless(context.Background(), "remote", stub.authorizeURL, OAuthConfig{})
	if _, err := FinishHeadless(context.Background(), home, "remote", p2, loc); err == nil {
		t.Fatal("state mismatch should be refused")
	}
}
