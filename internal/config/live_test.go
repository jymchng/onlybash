package config

import (
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/auth"
)

// A provider nobody named is chosen by a key that is stored while the server
// runs; the settings a server started with otherwise stay (card #320).
func TestLiveConfigFollowsStoredKeysAndFiles(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	t.Chdir(t.TempDir())
	for _, p := range BuiltinSettings().Providers {
		for _, e := range p.APIKeyEnv {
			t.Setenv(e, "")
		}
	}
	for _, e := range []string{"ONLYBASH_PROVIDER", "ONLYBASH_API_KEY", "ONLYBASH_BASE_URL", "ONLYBASH_MODEL"} {
		t.Setenv(e, "")
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c.APIToken = "control"
	l := NewLive(c)
	if got, err := l.Config(); err != nil || got != c {
		t.Fatalf("nothing changed: another Config, %v", err)
	}
	c.Provider = "gemini" // set by the program, as a test's stand-in is
	if got, _ := NewLive(c).Config(); got.Provider != "gemini" {
		t.Fatalf("the provider set after loading became %q", got.Provider)
	}
	c.Provider = "anthropic"
	if err := auth.NewStore(Home()).Put("openai", auth.Credential{Type: "api_key", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	got, err := l.Config()
	if err != nil || got.Provider != "openai" || got.ProviderConfig().APIKey != "k" || got.APIToken != "control" || c.Provider != "anthropic" {
		t.Fatalf("stored key: provider %q, %v", got.Provider, err)
	}
	if again, _ := l.Config(); again != got {
		t.Fatal("not kept while nothing changes")
	}
	if err := SetSettingAt(SettingsPath(), "provider", "deepseek"); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.Config(); got.Provider != "deepseek" || got.Model != got.Settings().Providers["deepseek"].Model {
		t.Fatalf("settings: provider %q, model %q", got.Provider, got.Model)
	}
	hand := &Config{Provider: "x"}
	if got, err := NewLive(hand).Config(); got != hand || err != nil {
		t.Fatal("a Config not loaded from files was replaced")
	}
}
