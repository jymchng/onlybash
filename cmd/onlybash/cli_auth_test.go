package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
)

func authTestConfig(t *testing.T, cfg *config.Config) {
	t.Helper()
	old := loadedConfig
	loadedConfig = func() *config.Config { return cfg }
	t.Cleanup(func() { loadedConfig = old })
}

func TestCLIAuthCanonicalProvider(t *testing.T) {
	for _, loaded := range []bool{false, true} {
		t.Run(fmt.Sprintf("loaded=%t", loaded), func(t *testing.T) {
			var cfg *config.Config
			if loaded {
				cfg = &config.Config{}
			}
			authTestConfig(t, cfg)
			for _, name := range []string{"codex", " CODEX ", "chatgpt", "ChatGPT", "chatgpt-oauth"} {
				if got := canonicalProvider(name); got != auth.ChatGPTProvider {
					t.Errorf("canonicalProvider(%q) = %q", name, got)
				}
			}
			if got := canonicalProvider(" OPENAI "); got != "openai" {
				t.Errorf("API-key provider = %q", got)
			}
			if loaded && canonicalProvider("claude") != "anthropic" {
				t.Error("configured provider aliases no longer resolve")
			}
		})
	}
}

func TestCLIAuthCanonicalProviderWithOverrides(t *testing.T) {
	home, _ := configHome(t)
	// An explicit provider named codex would win LookupProvider's alias
	// resolution, but must not redirect OAuth credentials to another key.
	settings := `{"providers":{"codex":{"api":"openai","auth":"apiKey"},"other":{"api":"openai","aliases":["chatgpt"]}}}`
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	authTestConfig(t, cfg)
	for _, name := range []string{"codex", "chatgpt", "chatgpt-oauth"} {
		if got := canonicalProvider(name); got != auth.ChatGPTProvider {
			t.Errorf("canonicalProvider(%q) = %q", name, got)
		}
	}
}

type authTestTransport func(*http.Request) (*http.Response, error)

func (f authTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCLIAuthOAuthLogin(t *testing.T) {
	for _, provider := range []string{"codex", "chatgpt"} {
		for _, loaded := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/loaded=%t", provider, loaded), func(t *testing.T) {
				t.Setenv("ONLYBASH_HOME", t.TempDir())
				t.Setenv("ANTHROPIC_API_KEY", "")
				var cfg *config.Config
				if loaded {
					cfg = &config.Config{}
				}
				authTestConfig(t, cfg)
				calls := 0
				old := http.DefaultTransport
				http.DefaultTransport = authTestTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					if req.Method != http.MethodPost || req.URL.Host != "auth.openai.com" {
						t.Fatalf("unexpected OAuth request: %s %s", req.Method, req.URL)
					}
					var body string
					switch req.URL.Path {
					case "/api/accounts/deviceauth/usercode":
						body = `{"device_auth_id":"test-id","user_code":"test-code"}`
					case "/api/accounts/deviceauth/token":
						body = `{"authorization_code":"test-authorization","code_verifier":"test-verifier"}`
					case "/oauth/token":
						claims := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"test@example.invalid","https://api.openai.com/auth":{"chatgpt_account_id":"test-account","chatgpt_plan_type":"plus"}}`))
						body = fmt.Sprintf(`{"access_token":"test-access","refresh_token":"test-refresh","id_token":"test.%s.test","expires_in":3600}`, claims)
					default:
						t.Fatalf("unexpected OAuth path: %s", req.URL.Path)
					}
					return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
				})
				t.Cleanup(func() { http.DefaultTransport = old })
				var stdout, stderr bytes.Buffer
				// An API key must not send codex down the API-key branch.
				code := runAuth([]string{"login", provider, "--device-auth", "--key", "not-an-api-key"}, &stdout, &stderr)
				if code != exitOK || calls != 3 {
					t.Fatalf("login: code=%d calls=%d stdout=%q stderr=%q", code, calls, stdout.String(), stderr.String())
				}
				creds, names, err := auth.NewStore(config.Home()).List()
				if err != nil || len(names) != 1 || names[0] != auth.ChatGPTProvider {
					t.Fatalf("stored providers: %v, %v", names, err)
				}
				cred := creds[auth.ChatGPTProvider]
				if cred.Type != "oauth" || cred.AccessToken != "test-access" || cred.Key != "" {
					t.Fatalf("incorrect stored OAuth credential: %+v", cred)
				}
				// Nothing else is set up, so the sign-in is used as it is.
				if !strings.Contains(stdout.String(), "Start with: onlybash") {
					t.Fatalf("login guidance: %s", stdout.String())
				}
			})
		}
	}
}

func TestCLIAuthOAuthFailureDoesNotStoreKey(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	authTestConfig(t, nil)
	old := http.DefaultTransport
	http.DefaultTransport = authTestTransport(func(*http.Request) (*http.Response, error) {
		return nil, context.Canceled
	})
	t.Cleanup(func() { http.DefaultTransport = old })
	var stdout, stderr bytes.Buffer
	if code := runAuth([]string{"login", "codex", "--device-auth", "--key", "not-an-api-key"}, &stdout, &stderr); code == exitOK {
		t.Fatal("OAuth failure reported success")
	}
	if !strings.Contains(stderr.String(), context.Canceled.Error()) {
		t.Fatalf("missing OAuth error: %s", stderr.String())
	}
	_, names, err := auth.NewStore(config.Home()).List()
	if err != nil || len(names) != 0 {
		t.Fatalf("failed OAuth wrote credentials: %v, %v", names, err)
	}
}

func TestCLIAuthLogoutAliases(t *testing.T) {
	for _, provider := range []string{"codex", "chatgpt"} {
		for _, loaded := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/loaded=%t", provider, loaded), func(t *testing.T) {
				t.Setenv("ONLYBASH_HOME", t.TempDir())
				var cfg *config.Config
				if loaded {
					cfg = &config.Config{}
				}
				authTestConfig(t, cfg)
				store := auth.NewStore(config.Home())
				if err := store.Put(auth.ChatGPTProvider, auth.Credential{Type: "oauth", AccessToken: "test-access"}); err != nil {
					t.Fatal(err)
				}
				var stdout, stderr bytes.Buffer
				if code := runAuth([]string{"logout", provider}, &stdout, &stderr); code != exitOK || !strings.Contains(stdout.String(), "logged out of chatgpt") {
					t.Fatalf("logout: %d %q %q", code, stdout.String(), stderr.String())
				}
				if _, ok, err := store.Get(auth.ChatGPTProvider); ok || err != nil {
					t.Fatalf("credential remains: ok=%t err=%v", ok, err)
				}
			})
		}
	}
}

func TestCLIAuthCodexGuidance(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	authTestConfig(t, nil)
	for _, args := range [][]string{{"help"}, {}, {"login"}} {
		var stdout, stderr bytes.Buffer
		runAuth(args, &stdout, &stderr)
		out := stdout.String() + stderr.String()
		if !strings.Contains(out, "codex") || strings.Contains(out, "auth login chatgpt") {
			t.Errorf("auth %v guidance: %s", args, out)
		}
	}
}
