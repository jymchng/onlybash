package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// freshHome is a home folder with nothing set up and no key in the environment.
func freshHome(t *testing.T) string {
	t.Helper()
	home, _ := configHome(t)
	t.Setenv("ONLYBASH_SERVER", "")
	for _, p := range config.BuiltinSettings().Providers {
		for _, e := range p.APIKeyEnv {
			t.Setenv(e, "")
		}
	}
	old := loadedConfig
	loadedConfig = func() *config.Config { c, _ := config.Load(); return c }
	t.Cleanup(func() { loadedConfig = old })
	return home
}

// With nothing set up, the first start says what to run and leaves no daemon
// behind that would not know the key set next; doctor and config check say
// the same (card #201).
func TestFirstStartWithNothingSetUp(t *testing.T) {
	home := freshHome(t)
	const want = "No model provider is set up. Sign in with ChatGPT: onlybash auth login codex"
	code, _, errOut := run("-p", "hi")
	if code != exitError || !strings.Contains(errOut, want) {
		t.Fatalf("-p: %d %q", code, errOut)
	}
	// A script reads it as the result (card #411).
	for _, format := range []string{"json", "stream-json"} {
		code, out, errOut := run("-p", "--verbose", "--output-format", format, "hi")
		var res struct {
			Type, Result string
			IsError      bool `json:"is_error"`
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil || code != exitError || errOut != "" || res.Type != "result" || !res.IsError || !strings.Contains(res.Result, want) {
			t.Errorf("%s: %d %q %q %v", format, code, out, errOut, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "daemon.lock")); err == nil {
		t.Fatal("a daemon was started")
	}
	if code, out, _ := run("doctor"); code != exitError || !strings.Contains(out, want) {
		t.Fatalf("doctor: %d %s", code, out)
	}
	if _, out, _ := run("config", "check"); !strings.Contains(out, want) {
		t.Fatalf("config check: %s", out)
	}
}

func TestAuthLoginSaysWhatIsNext(t *testing.T) {
	freshHome(t)
	if code, out, _ := run("auth", "login", "openai", "--key", "sk-fake-0123456789abcdef"); code != exitOK || !strings.Contains(out, "Start with: onlybash") || strings.Contains(out, "sk-fake-0123456789abcdef") {
		t.Fatalf("%d %q", code, out)
	}
	if code, _, errOut := run("auth", "login", "opnai", "--key", "k"); code != exitError || !strings.Contains(errOut, "Did you mean: onlybash auth login openai") {
		t.Fatalf("%d %q", code, errOut)
	}
	if err := config.SetSettingAt(config.SettingsPath(), "provider", "groq"); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := run("auth", "login", "openai", "--key", "sk-fake-0123456789abcdef"); !strings.Contains(out, "To use openai: onlybash config set provider openai") {
		t.Fatalf("%q", out)
	}
}

// doctor asks the provider with the key, so it finds what a turn would.
func TestDoctorTestsTheKeyAndTheModel(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
		model  string
		want   string
		code   int
	}{
		{"wrong key", 401, `{"error":{"message":"nope"}}`, "m1", "gw refused the API key (HTTP 401). Correct the variable GW_KEY, then run: onlybash restart · gw says: nope", exitError},
		{"unknown model", 200, `{"data":[{"id":"m1"}]}`, "m9", "model m9 is not in that list", exitOK},
		{"no models", 200, `{"data":[]}`, "", "gw lists no models. Name one: onlybash --model ID", exitError},
		{"no tools", 200, `{"data":[{"id":"m1","supported_parameters":["max_tokens"]}]}`, "m1", "gw says that the model m1 takes no tools, and OnlyBash needs them", exitError},
		{"no list", 404, `nothing here`, "m1", "- model list: none", exitOK},
		{"fine", 200, `{"data":[{"id":"m1"}]}`, "m1", "No installation issues found.", exitOK},
	} {
		t.Run(c.name, func(t *testing.T) {
			freshHome(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer sk-fake-gw" {
					t.Errorf("the key was not sent")
				}
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			t.Setenv("GW_KEY", "sk-fake-gw")
			b, _ := json.Marshal(map[string]any{"provider": "gw", "model": c.model, "providers": map[string]any{
				"gw": map[string]any{"api": "openai", "baseUrl": srv.URL + "/v1", "apiKeyEnv": []string{"GW_KEY"}, "discoverModels": true}}})
			if err := os.WriteFile(config.SettingsPath(), b, 0o600); err != nil {
				t.Fatal(err)
			}
			code, out, _ := run("doctor")
			if !strings.Contains(out, c.want) || strings.Contains(out, "sk-fake-gw") {
				t.Fatalf("%d\n%s", code, out)
			}
			if code != c.code && !strings.Contains(out, "sandbox") {
				t.Fatalf("exit %d, want %d\n%s", code, c.code, out)
			}
		})
	}
}

// The key question runs in raw mode: the editing keys work, and a dot stands
// for each character, never the character itself.
func TestReadHidden(t *testing.T) {
	for in, want := range map[string][2]string{
		"sk-1\r":                       {"sk-1", "●●●●"},
		"sk-12\x7f\r":                  {"sk-1", "●●●●"},
		"wrong\x15 sk-1 \nmore":        {"sk-1", "●●●●●●"},
		"\x7f\r":                       {"", ""},
		"s\x1b[D\x1b[3~k\x1bOA\r":      {"sk", "●●"},
		"\x1b[200~sk-1\x1b[201~\r":     {"sk-1", "●●●●"},
		"sk-0123456789\r":              {"sk-0123456789", "●●●●●●●●"}, // the row is full
		"sk-0123456789\x7f\x7f\r":      {"sk-01234567", "●●●●●●●●"},
		"sk-0123\x7f\x7f\x7f\x7fabc\r": {"sk-abc", "●●●●●●"},
	} {
		var out strings.Builder
		got, err := readHidden(strings.NewReader(in), &out, 8)
		if err != nil || got != want[0] {
			t.Errorf("%q: %q, %v", in, got, err)
		}
		var row []rune // what the terminal shows
		for _, c := range strings.ReplaceAll(out.String(), "\b \b", "\b") {
			if c == '\b' {
				row = row[:len(row)-1]
			} else {
				row = append(row, c)
			}
		}
		if string(row) != want[1] {
			t.Errorf("%q shows %q, want %q", in, string(row), want[1])
		}
	}
	if _, err := readHidden(strings.NewReader("sk-\x03"), io.Discard, 8); err == nil {
		t.Error("ctrl+c stored a key")
	}
}
