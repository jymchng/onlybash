package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// auth status is JSON for a script, whose exit code says whether the provider
// in use can be used. No key is in it.
func TestAuthStatusIsJSON(t *testing.T) {
	const key = "sk-secret-0123456789abcdef"
	for _, c := range []struct {
		name, settings, env string
		in                  bool
		method, provider    string
	}{
		{"nothing", `{}`, "", false, "none", ""},
		{"a key in the environment", `{"provider":"openai"}`, key, true, "api_key", "openai"},
		{"another provider's key", `{"provider":"anthropic"}`, key, false, "none", "anthropic"},
		{"a helper", `{"provider":"gw","providers":{"gw":{"api":"openai","baseUrl":"http://127.0.0.1:1","apiKeyHelper":"echo x"}}}`, "", true, "api_key_helper", "gw"},
	} {
		home, _ := configHome(t)
		t.Setenv("OPENAI_API_KEY", c.env)
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(c.settings), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		authTestConfig(t, cfg)
		var out, errb bytes.Buffer
		code := runCLI([]string{"auth", "status"}, &out, &errb)
		var got struct {
			LoggedIn        bool
			AuthMethod      string
			Provider        string
			Problem         string
			ConfigDirectory string
			Providers       []map[string]any
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Errorf("%s: %v\n%s", c.name, err, out.String())
			continue
		}
		want := exitError
		if c.in {
			want = exitOK
		}
		if code != want || got.LoggedIn != c.in || got.AuthMethod != c.method || got.Provider != c.provider || got.ConfigDirectory != home || (got.Problem == "") != c.in || got.Providers == nil {
			t.Errorf("%s: %d %s", c.name, code, out.String())
		}
		if strings.Contains(out.String(), key) {
			t.Errorf("%s: the key is in it", c.name)
		}
		for _, args := range [][]string{{"auth", "status", "--text"}, {"auth"}} {
			out.Reset()
			if code := runCLI(args, &out, &errb); !strings.Contains(out.String(), "PROVIDER") || len(args) > 1 && code != want || len(args) == 1 && code != exitOK {
				t.Errorf("%s: %q: %d %s", c.name, args, code, out.String())
			}
		}
	}
}
