package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStoreRoundTripAndMode(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if err := s.Put("OpenAI", Credential{Type: "api_key", Key: "sk-test-123456789"}); err != nil {
		t.Fatal(err)
	}
	if got := s.APIKey("openai"); got != "sk-test-123456789" {
		t.Fatalf("APIKey = %q", got)
	}
	fi, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v err %v", fi.Mode(), err)
	}
	if ok, _ := s.Delete("openai"); !ok {
		t.Fatal("delete reported nothing")
	}
	if s.APIKey("openai") != "" {
		t.Fatal("key survived delete")
	}
}

func TestMaskHidesSecret(t *testing.T) {
	m := Mask("sk-ant-api03-abcdefghijklmnop")
	if strings.Contains(m, "abcdefghij") || !strings.HasSuffix(m, "mnop") {
		t.Fatalf("Mask = %q", m)
	}
}

func fakeIDToken(account, email string) string {
	claims, _ := json.Marshal(map[string]any{
		"email":                       email,
		"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": account, "chatgpt_plan_type": "plus"},
	})
	return "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".sig"
}

// fakeAuth mimics auth.openai.com's device-code and token endpoints.
func fakeAuth(t *testing.T, pendingPolls int32) *httptest.Server {
	var polls atomic.Int32
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/accounts/deviceauth/usercode":
			_ = json.NewEncoder(w).Encode(map[string]any{"device_auth_id": "da_1", "user_code": "ABCD-1234", "interval": "0"})
		case "/api/accounts/deviceauth/token":
			if polls.Add(1) <= pendingPolls {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "deviceauth_authorization_pending"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"authorization_code": "code-1", "code_verifier": "ver-1"})
		case "/oauth/token":
			_ = r.ParseForm()
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				if r.Form.Get("code") != "code-1" || r.Form.Get("code_verifier") != "ver-1" ||
					r.Form.Get("redirect_uri") != deviceRedirectURI || r.Form.Get("client_id") != chatgptClientID {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at-1", "refresh_token": "rt-1",
					"id_token": fakeIDToken("acct-9", "me@example.com"), "expires_in": 1})
			case "refresh_token":
				if r.Form.Get("refresh_token") != "rt-1" {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at-2",
					"id_token": fakeIDToken("acct-9", "me@example.com"), "expires_in": 3600})
			}
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestDeviceLoginAndRefresh(t *testing.T) {
	srv := fakeAuth(t, 2)
	defer srv.Close()
	old := chatgptOrigin
	chatgptOrigin = srv.URL
	defer func() { chatgptOrigin = old }()

	ctx := context.Background()
	dc, err := StartDeviceLogin(ctx)
	if err != nil || dc.UserCode != "ABCD-1234" {
		t.Fatalf("start: %v %+v", err, dc)
	}
	dc.Interval = time.Millisecond
	cred, err := PollDeviceLogin(ctx, dc)
	if err != nil {
		t.Fatal(err)
	}
	if cred.AccountID != "acct-9" || cred.Email != "me@example.com" || cred.Plan != "plus" || cred.AccessToken != "at-1" {
		t.Fatalf("cred = %+v", cred)
	}

	// The token expires within the refresh margin, so the source refreshes
	// and saves it, keeping the old refresh token.
	store := NewStore(t.TempDir())
	if err := store.Put(ChatGPTProvider, cred); err != nil {
		t.Fatal(err)
	}
	tok, acct, err := store.TokenSource()(ctx)
	if err != nil || tok != "at-2" || acct != "acct-9" {
		t.Fatalf("token source: %q %q %v", tok, acct, err)
	}
	saved, _, _ := store.Get(ChatGPTProvider)
	if saved.RefreshToken != "rt-1" || saved.AccessToken != "at-2" {
		t.Fatalf("saved = %+v", saved)
	}

	// A dead refresh token asks for a new sign-in.
	saved.RefreshToken, saved.ExpiresAt = "gone", time.Now()
	_ = store.Put(ChatGPTProvider, saved)
	if _, _, err := store.TokenSource()(ctx); err != ErrSignInAgain {
		t.Fatalf("err = %v, want ErrSignInAgain", err)
	}
}

// The answers of auth.openai.com as measured on 2026-12-25: its errors are
// objects, and a token it no longer takes gets a 401.
func TestChatGPTErrorObjects(t *testing.T) {
	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	old := chatgptOrigin
	chatgptOrigin = srv.URL
	defer func() { chatgptOrigin = old }()
	object := func(code string) string {
		return `{"error": {"message": "secret-1", "type": "invalid_request_error", "param": null, "code": "` + code + `"}}`
	}
	ctx := context.Background()
	for _, c := range []struct {
		status    int
		body      string
		signAgain bool
		says      string
	}{
		{401, object("token_expired"), true, ""},
		{401, object("refresh_token_reused"), true, ""},
		{400, object("refresh_token_expired"), true, ""},
		{400, object("invalid_grant"), true, ""},
		{401, `{"error": "invalid_grant"}`, true, ""},
		{400, `{"error_code": "refresh_token_invalidated"}`, true, ""},
		{401, ``, true, ""},
		{429, object("rate_limited"), false, "HTTP 429 rate_limited"},
		{403, `<html>secret-1</html>`, false, "HTTP 403"},
		{503, `{"error": {"message": "secret-1", "code": null}}`, false, "HTTP 503"},
	} {
		status, body = c.status, c.body
		_, err := RefreshChatGPT(ctx, Credential{RefreshToken: "rt"})
		if (err == ErrSignInAgain) != c.signAgain || err == nil || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), "secret") {
			t.Errorf("renewal, %d %s: %v", c.status, c.body, err)
		}
	}
	// A sign-in that fails is no session that expired.
	status, body = 401, object("token_expired")
	if _, err := exchangeCode(ctx, "c", "v", "r"); err == nil || !strings.Contains(err.Error(), "HTTP 401 token_expired") {
		t.Errorf("sign-in: %v", err)
	}
	status, body = 404, object("deviceauth_not_found")
	dc := &DeviceCode{ExpiresAt: time.Now().Add(time.Minute), Interval: time.Millisecond}
	if _, err := PollDeviceLogin(ctx, dc); err == nil || !strings.Contains(err.Error(), "HTTP 404 deviceauth_not_found") {
		t.Errorf("device code: %v", err)
	}
}

func TestSignInGuidanceUsesCodexCommand(t *testing.T) {
	t.Parallel()
	_, _, err := NewStore(t.TempDir()).TokenSource()(context.Background())
	for _, got := range []error{err, ErrSignInAgain} {
		if got == nil || !strings.Contains(got.Error(), "onlybash auth login codex") || strings.Contains(got.Error(), "auth login chatgpt") {
			t.Fatalf("guidance: %v", got)
		}
	}
}

// Two stores of one file, as the daemon and a command have, undo nothing of
// each other.
func TestStoresOfOneFile(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 10 {
				if err := NewStore(dir).Put(fmt.Sprintf("p%d-%d", i, j), Credential{Type: "api_key", Key: "k"}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if _, names, err := NewStore(dir).List(); err != nil || len(names) != 80 {
		t.Errorf("%d of 80 are left: %v", len(names), err)
	}
}

// At most a quarter of a key is shown, and nothing of a short one.
func TestMaskOfAnyLength(t *testing.T) {
	const key = "sk-fake_0a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t"
	for n := range len(key) + 1 {
		m := Mask(key[:n])
		shown := len(m) - len("…")
		if n < 20 && m != Hidden || n >= 20 && (shown > n/4 || !strings.HasPrefix(m, "s") || !strings.HasSuffix(m, key[n-4:n])) {
			t.Errorf("%d letters: %s", n, m)
		}
	}
}

func TestShown(t *testing.T) {
	for _, name := range []string{"opnai", "my-gateway", "gw2", "MyGateway", "local-llama"} {
		if Shown(name) != `"`+name+`"` {
			t.Errorf("%s is a name", name)
		}
	}
	for _, key := range []string{"sk-abc", "a1b2c3d4e5f6", "Zz9Yy8", "abcdefghijklmnopqrstuvwxyz"} {
		if Shown(key) != Hidden {
			t.Errorf("%s could be a key", key)
		}
	}
}
