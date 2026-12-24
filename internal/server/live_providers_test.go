package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/remote"
)

// emptyHome is a fresh home without any provider's key.
func emptyHome(t *testing.T) {
	t.Helper()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	t.Chdir(t.TempDir())
	for _, p := range config.BuiltinSettings().Providers {
		for _, e := range p.APIKeyEnv {
			t.Setenv(e, "")
		}
	}
	for _, e := range []string{"ONLYBASH_PROVIDER", "ONLYBASH_API_KEY", "ONLYBASH_BASE_URL", "ONLYBASH_MODEL", "ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_MODEL"} {
		t.Setenv(e, "")
	}
}

func userSettings(t *testing.T, text string) {
	t.Helper()
	if err := os.WriteFile(config.SettingsPath(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func gateway(t *testing.T, says string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"data":[{"id":"`+says+`-1"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"`+says+`"}],"stop_reason":"end_turn"}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// A server that started with no provider uses one that is written into the
// settings later, follows a change of it, and stops using one that is taken
// out, all without a restart (card #320).
func TestProvidersFollowTheSettings(t *testing.T) {
	emptyHome(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(context.Background(), cfg, Options{Remote: remote.New(func() (map[string]config.RemoteHost, error) { return nil, nil }, "")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	says := func(p model.Provider) string {
		t.Helper()
		resp, err := p.Complete(context.Background(), model.Request{Messages: []model.Message{{Role: model.RoleUser, Content: "hi"}}})
		if err != nil {
			t.Fatal(err)
		}
		return resp.Message.Content
	}
	one, two := gateway(t, "one"), gateway(t, "two")
	entry := func(url string) string {
		return `{"provider":"gw","providers":{"gw":{"api":"anthropic","auth":"none","baseUrl":"` + url + `","model":"m","discoverModels":true}}}`
	}

	if _, err := s.providerFor("gw"); err == nil || !strings.Contains(err.Error(), `provider "gw" is not defined`) || !strings.Contains(err.Error(), "onlybash config add-provider gw") {
		t.Fatalf("not defined: %v", err)
	}
	if _, err := s.providerFor(""); err == nil {
		t.Fatal("a provider out of nothing")
	}

	userSettings(t, entry(one))
	running, err := s.providerFor("gw")
	if err != nil || says(running) != "one" {
		t.Fatalf("added: %v", err)
	}
	if p, err := s.providerFor(""); err != nil || p != running {
		t.Fatalf("the default provider: %v, the same client: %t", err, p == running)
	}
	if id, err := s.providers.defaultModel(context.Background(), ""); err != nil || id != "m" {
		t.Fatalf("default model %q, %v", id, err)
	}
	if c := s.providers.Catalog(context.Background(), ""); c.Provider != "gw" || c.Model != "m" {
		t.Fatalf("catalog of %q, model %q", c.Provider, c.Model)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/agents", strings.NewReader(`{"name":"a"}`)))
	var agent struct{ Provider, Model string }
	if _ = json.Unmarshal(rec.Body.Bytes(), &agent); agent.Provider != "gw" || agent.Model != "m" {
		t.Fatalf("new agent: %d %s", rec.Code, rec.Body)
	}

	// A setting that is not about providers keeps the client.
	userSettings(t, strings.Replace(entry(one), `{`, `{"theme":"dark",`, 1))
	if p, err := s.providerFor("gw"); err != nil || p != running {
		t.Fatalf("another setting: %v, the same client: %t", err, p == running)
	}

	userSettings(t, entry(two))
	if p, err := s.providerFor("gw"); err != nil || says(p) != "two" {
		t.Fatalf("changed: %v", err)
	}
	if c := s.providers.Catalog(context.Background(), ""); !strings.Contains(strings.Join(modelsOf(c.Providers, "gw"), " "), "two-1") {
		t.Fatalf("the model list is still the old address's: %v", modelsOf(c.Providers, "gw"))
	}
	if says(running) != "one" {
		t.Fatal("a running turn's client changed")
	}

	// Half a file, as an editor may leave it: the last good settings count,
	// and what is not in them is not said to be missing.
	userSettings(t, `{"provider":"gw",`)
	if p, err := s.providerFor("gw"); err != nil || says(p) != "two" {
		t.Fatalf("broken file: %v", err)
	}
	if _, err := s.providerFor("new"); err == nil || !strings.Contains(err.Error(), "settings.json") || strings.Contains(err.Error(), "add-provider") {
		t.Fatalf("broken file, unknown provider: %v", err)
	}

	userSettings(t, `{}`)
	if _, err := s.providerFor("gw"); err == nil || !strings.Contains(err.Error(), `provider "gw" is not defined`) {
		t.Fatalf("removed: %v", err)
	}

	// Defined, but not ready: what it lacks, and not that it must be saved.
	userSettings(t, `{"provider":"gw","providers":{"gw":{"api":"anthropic","apiKeyEnv":"GW_TEST_KEY","baseUrl":"`+one+`"}}}`)
	for _, name := range []string{"", "gw"} {
		_, err := s.providerFor(name)
		if err == nil || !strings.HasPrefix(err.Error(), "gw has no API key.") || !strings.Contains(err.Error(), "GW_TEST_KEY") || strings.Contains(err.Error(), "add-provider") || strings.Contains(err.Error(), "save them") {
			t.Fatalf("no key (%q): %v", name, err)
		}
	}
}

// A host that got its provider after it started accepts sessions.
func TestSpawnAcceptedOnceAProviderIsThere(t *testing.T) {
	emptyHome(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(context.Background(), cfg, Options{Remote: remote.New(func() (map[string]config.RemoteHost, error) { return nil, nil }, "")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	accept := func() string {
		_, err := s.remote.AcceptSpawn(context.Background(), []byte(`{"prompt":""}`), "")
		if err == nil {
			t.Fatal("an empty prompt was accepted")
		}
		return err.Error()
	}
	if got := accept(); !strings.Contains(got, "no model provider") {
		t.Fatalf("without a provider: %s", got)
	}
	userSettings(t, `{"provider":"gw","providers":{"gw":{"api":"anthropic","auth":"none","baseUrl":"`+gateway(t, "one")+`","model":"m"}}}`)
	if got := accept(); !strings.Contains(got, "prompt is required") {
		t.Fatalf("with a provider: %s", got)
	}
}

func modelsOf(list []api.ProviderModels, name string) []string {
	for _, p := range list {
		if p.Name == name {
			return p.Models
		}
	}
	return nil
}
