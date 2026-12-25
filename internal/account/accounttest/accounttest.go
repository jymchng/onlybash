// Package accounttest is a stand-in for the sign-in of onlybash.uvwx.ai, with
// a key of its own, for tests. No program imports it: a released OnlyBash has
// nothing that changes its keys.
package accounttest

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"time"
)

var key = ed25519.NewKeyFromSeed([]byte("the key of tests, known to all!!"))

// Kid names the test key, as the website names its own.
var Kid = func() string {
	sum := sha256.Sum256(key.Public().(ed25519.PublicKey))
	return base64.RawURLEncoding.EncodeToString(sum[:])[:8]
}()

// PublicKeys is the list that a program for tests is built with.
var PublicKeys = Kid + "=" + base64.RawURLEncoding.EncodeToString(key.Public().(ed25519.PublicKey))

// LDFlags are for a program that a test builds, which then takes Token.
func LDFlags() string {
	return "-X github.com/jymchng/onlybash/internal/account.publicKeys=" + PublicKeys
}

// Claims are what a token says.
type Claims struct {
	V     int    `json:"v"`
	Kid   string `json:"kid"`
	Sub   string `json:"sub"`
	Email string `json:"email"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Iat   int64  `json:"iat"`
	Exp   int64  `json:"exp"`
	Auth  int64  `json:"auth_time,omitempty"` // of a person: renewals end a year later
}

// New is a good token's content.
func New(kind string, at time.Time) Claims {
	days := 30
	if kind == "automation" {
		days = 365
	}
	c := Claims{1, Kid, "github:1", "person@example.com", "Test Person", kind, at.Unix(), at.Add(time.Duration(days) * 24 * time.Hour).Unix(), 0}
	if kind == "person" {
		c.Auth = c.Iat
	}
	return c
}

// Sign makes the token of c.
func Sign(c Claims) string { return SignWith(c, key) }

// SignWith signs with another key.
func SignWith(c Claims, k ed25519.PrivateKey) string {
	raw, _ := json.Marshal(c)
	body := base64.RawURLEncoding.EncodeToString(raw)
	return body + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(k, []byte("onlybash-cli."+body)))
}

// Token is a good token of now.
func Token(kind string) string { return Sign(New(kind, time.Now())) }

// Site is the stand-in website. Its page has no buttons: opening it is
// allowing it.
type Site struct {
	*httptest.Server
	mu sync.Mutex
	// Now is the site's clock; Refuse makes its answers to POST an error.
	Now    func() time.Time
	Refuse int
	// NotSetUp is a website without Google and GitHub.
	NotSetUp bool
	Posts    []string // paths, in order
	codes    map[string][2]string
}

// Handler is the website for a server of one's own.
func (s *Site) Handler() http.Handler {
	s.codes = map[string][2]string{}
	if s.Now == nil {
		s.Now = time.Now
	}
	return http.HandlerFunc(s.serve)
}

// Start serves a site.
func Start() *Site {
	s := &Site{}
	s.Server = httptest.NewServer(s.Handler())
	return s
}

// Set changes the site while it runs.
func (s *Site) Set(change func(*Site)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s)
}

func (s *Site) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := r.URL.Query()
	fail := func(status int, code string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"error":%q,"message":"The stand-in says %s."}`, code, code)
	}
	give := func(kind string) {
		_ = json.NewEncoder(w).Encode(map[string]any{"token": Sign(New(kind, s.Now()))})
	}
	if r.Method == http.MethodPost {
		s.Posts = append(s.Posts, r.URL.Path)
		if s.Refuse != 0 {
			fail(s.Refuse, "not_set_up")
			return
		}
	}
	switch r.URL.Path {
	case "/auth/cli":
		if s.NotSetUp { // as the website's page
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, "<p>Sign-in is not set up yet.</p>")
			return
		}
		kind := q.Get("kind")
		if kind == "" {
			kind = "person"
		}
		code := fmt.Sprintf("code-%d", len(s.codes)+1)
		s.codes[code] = [2]string{q.Get("challenge"), kind}
		if port := q.Get("port"); port != "" {
			http.Redirect(w, r, "http://127.0.0.1:"+port+"/callback?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode(), http.StatusSeeOther)
			return
		}
		fmt.Fprint(w, code)
	case "/auth/cli/done":
		fmt.Fprint(w, "You can close this page.")
	case "/auth/cli/token":
		var in struct{ Code, Verifier, Kind string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		sum := sha256.Sum256([]byte(in.Verifier))
		if c, ok := s.codes[in.Code]; !ok || c != [2]string{base64.RawURLEncoding.EncodeToString(sum[:]), in.Kind} {
			fail(http.StatusBadRequest, "invalid_code")
			return
		}
		delete(s.codes, in.Code)
		give(in.Kind)
	case "/auth/cli/renew":
		body, _, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ".")
		raw, _ := base64.RawURLEncoding.DecodeString(body)
		var c Claims
		if json.Unmarshal(raw, &c) != nil || c.Kind != "person" || s.Now().Unix() >= c.Exp {
			fail(http.StatusUnauthorized, "invalid_token")
			return
		}
		year := c.Auth + 365*24*3600
		if c.Auth == 0 || s.Now().Unix() >= year {
			fail(http.StatusUnauthorized, "sign_in_again")
			return
		}
		fresh := New(c.Kind, s.Now())
		fresh.Auth, fresh.Exp = c.Auth, min(fresh.Exp, year)
		if fresh.Exp <= c.Exp {
			fresh = c
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"token": Sign(fresh)})
	default:
		http.NotFound(w, r)
	}
}
