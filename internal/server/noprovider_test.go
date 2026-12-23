package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

// A task on a provider that could not be built says why, not only that
// there is none.
func TestNoProviderNamesCause(t *testing.T) {
	t.Parallel()
	s := &Server{providerErr: errors.New("anthropic: api key is required")}
	if _, err := s.providerFor(""); err == nil || !strings.Contains(err.Error(), "anthropic: api key is required") || !strings.Contains(err.Error(), "onlybash doctor") {
		t.Fatalf("err = %v", err)
	}
	if err := (&Server{}).noProvider(); err.Error() != "no model provider configured" {
		t.Fatalf("no cause: %v", err)
	}
}

// An agent's provider other than the active one that cannot be built names
// the provider and how to save it.
func TestOtherProviderHint(t *testing.T) {
	h := otherProviderHint("anthropic")
	for _, want := range []string{`provider "anthropic"`, "onlybash config add-provider anthropic", "onlybash config check"} {
		if !strings.Contains(h, want) {
			t.Fatalf("hint %q lacks %q", h, want)
		}
	}
}

// A key stored while the daemon runs is used by the next turn, for the
// provider it started with too; until then the message says what to run
// (card #201).
func TestStoredKeyCountsWithoutRestart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	for _, p := range config.BuiltinSettings().Providers {
		for _, e := range p.APIKeyEnv {
			t.Setenv(e, "")
		}
	}
	for _, e := range []string{"ONLYBASH_PROVIDER", "ONLYBASH_API_KEY", "ONLYBASH_BASE_URL", "ONLYBASH_MODEL"} {
		t.Setenv(e, "")
	}
	if err := config.SetSettingAt(config.SettingsPath(), "provider", "anthropic"); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Config: cfg}
	_, s.providerErr = model.NewFromConfig(cfg.ProviderConfig())
	s.providers = newProviderSet(s)
	const want = "anthropic has no API key. Store one: onlybash auth login anthropic"
	if _, err := s.providerFor(""); err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("no key: %v", err)
	}
	if _, err := s.providers.defaultModel(context.Background(), "anthropic"); err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Fatalf("no model: %v", err)
	}
	var last model.Provider
	for _, key := range []string{"wrong", "right"} {
		if err := auth.NewStore(home).Put("anthropic", auth.Credential{Type: "api_key", Key: key}); err != nil {
			t.Fatal(err)
		}
		p, err := s.providerFor("anthropic")
		if err != nil || p == last {
			t.Fatalf("key %s: %v, the old client: %t", key, err, p == last)
		}
		last = p
	}
	if again, _ := s.providerFor(""); again != last {
		t.Fatal("the client is not kept while the key stays")
	}
}
