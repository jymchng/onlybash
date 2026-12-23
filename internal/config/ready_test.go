package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/auth"
)

// With no provider named, the one that has a credential is used, so signing
// in and starting is enough; several are not guessed between (card #201).
func TestProviderChosenByItsCredential(t *testing.T) {
	for _, c := range []struct {
		name, settings string
		env            map[string]string
		stored         []string
		provider       string
		problem        string // "" when ready
	}{
		{name: "nothing", provider: "anthropic", problem: "No model provider is set up."},
		{name: "one stored", stored: []string{"openai"}, provider: "openai"},
		{name: "signed in to ChatGPT", stored: []string{"chatgpt"}, provider: "chatgpt"},
		{name: "one variable", env: map[string]string{"GROQ_API_KEY": "k"}, provider: "groq"},
		{name: "stored before variable", stored: []string{"openai"}, env: map[string]string{"GROQ_API_KEY": "k"}, provider: "openai"},
		{name: "anthropic first", stored: []string{"openai"}, env: map[string]string{"ANTHROPIC_API_KEY": "k"}, provider: "anthropic"},
		{name: "several", env: map[string]string{"GROQ_API_KEY": "k", "OPENAI_API_KEY": "k"}, provider: "anthropic", problem: "Several providers have a key (groq, openai). Choose one: onlybash config set provider groq"},
		{name: "chosen stays", settings: `{"provider":"anthropic"}`, stored: []string{"openai"}, provider: "anthropic", problem: "anthropic has no API key. Store one: onlybash auth login anthropic"},
		{name: "no address", settings: `{"provider":"azure"}`, env: map[string]string{"AZURE_OPENAI_API_KEY": "k"}, provider: "azure", problem: "azure has no address. Set it: onlybash config set providers.azure.baseUrl URL"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("ONLYBASH_HOME", home)
			t.Chdir(t.TempDir())
			for _, k := range []string{"ONLYBASH_PROVIDER", "ONLYBASH_API_KEY", "ONLYBASH_BASE_URL", "ONLYBASH_MODEL"} {
				t.Setenv(k, "")
			}
			for _, p := range BuiltinSettings().Providers {
				for _, e := range p.APIKeyEnv {
					t.Setenv(e, c.env[e])
				}
			}
			if c.settings != "" {
				if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(c.settings), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range c.stored {
				if err := auth.NewStore(home).Put(name, auth.Credential{Type: "api_key", Key: "k"}); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			got := cfg.ProviderProblem(cfg.Provider)
			if cfg.Provider != c.provider || (got == "") != (c.problem == "") || !strings.HasPrefix(got, c.problem) {
				t.Fatalf("provider %s, problem %q", cfg.Provider, got)
			}
		})
	}
}

func TestWrongTypeSaysWhatIsWanted(t *testing.T) {
	err := CheckSettings([]byte(`{"provider": 5}`))
	if err == nil || err.Error() != "provider: want a text in quotes, not number" {
		t.Fatal(err)
	}
}

func TestBrokenSettingsNameTheLine(t *testing.T) {
	err := CheckSettings([]byte("{\n  \"model\": \"m\",\n  \"provider\": x\n}"))
	if err == nil || !strings.Contains(err.Error(), "(line 3)") {
		t.Fatal(err)
	}
}
