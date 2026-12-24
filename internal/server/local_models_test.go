package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/remote"
)

func TestLocalModelsFoundByThemselves(t *testing.T) {
	emptyHome(t)
	t.Setenv("VLLM_API_KEY", "person-key")
	var asked atomic.Int64
	hold := make(chan struct{})
	serve := func(h http.HandlerFunc) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			if r.Header.Get("Authorization") != "" {
				t.Error("a key was sent")
			}
			h(w, r)
		}))
		t.Cleanup(s.Close)
		return s.URL + "/v1"
	}
	ollama := serve(func(w http.ResponseWriter, _ *http.Request) {
		<-hold
		fmt.Fprint(w, `{"data":[{"id":"qwen3:8b"},{"id":"gemma3:4b"}]}`)
	})
	empty := serve(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"object":"list","data":null}`) })
	locked := serve(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401); fmt.Fprint(w, `{"error":"key"}`) })
	gone := httptest.NewServer(nil)
	gone.Close()
	write := func(more string) {
		userSettings(t, fmt.Sprintf(`{%s"provider":"gw","model":"m","providers":{"gw":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:1/v1","models":["m"]},
			"ollama":{"baseUrl":%q},"lmstudio":{"baseUrl":%q},"vllm":{"baseUrl":%q},"llamacpp":{"baseUrl":%q}}}`, more, ollama, empty, locked, gone.URL+"/v1"))
	}
	write("")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(context.Background(), cfg, Options{Remote: remote.New(func() (map[string]config.RemoteHost, error) { return nil, nil }, "")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	get := func(query string) (api.ModelCatalog, map[string]api.ProviderModels) {
		t.Helper()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models"+query, nil))
		var c api.ModelCatalog
		if err := json.Unmarshal(rec.Body.Bytes(), &c); rec.Code != 200 || err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		by := map[string]api.ProviderModels{}
		for _, p := range c.Providers {
			by[p.Name] = p
		}
		return c, by
	}
	if asked.Load() != 0 {
		t.Error("the start asked them")
	}

	// The answer does not wait for a server that takes its time.
	c, by := get("")
	if !c.Detecting || by["ollama"].Reachable != nil || by["ollama"].Configured {
		t.Fatalf("while looking: %v %+v", c.Detecting, by["ollama"])
	}
	close(hold)
	settle := func() map[string]api.ProviderModels {
		t.Helper()
		for range 500 {
			if c, by := get(""); !c.Detecting {
				return by
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the look never ends")
		return nil
	}
	by = settle()
	for name, want := range map[string]string{
		"ollama":   "configured=true reachable=true detected=true [qwen3:8b gemma3:4b] ",
		"lmstudio": "configured=true reachable=true detected=true [] ",
		"vllm":     "configured=false reachable=true detected=true [] it asks for a key",
		"llamacpp": "configured=false reachable=false detected=false [] ",
	} {
		p := by[name]
		if p.Reachable == nil || p.Detected == nil {
			t.Errorf("%s: nobody looked", name)
		} else if got := fmt.Sprintf("configured=%v reachable=%v detected=%v %v %s", p.Configured, *p.Reachable, *p.Detected, p.Models, p.Error); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
		if p.Start == "" {
			t.Errorf("%s: does not say how to start it", name)
		}
	}

	// Kept for a while, renewed when asked to and after that while.
	if n := asked.Load(); n != 3 {
		t.Errorf("%d requests, want one for each server", n)
	}
	get("?detect=now")
	settle()
	if n := asked.Load(); n != 6 {
		t.Errorf("%d requests after detect=now", n)
	}
	s.providers.mu.Lock()
	s.providers.local.at = time.Now().Add(-localLookTTL)
	s.providers.mu.Unlock()
	get("")
	settle()
	if n := asked.Load(); n != 9 {
		t.Errorf("%d requests after the result is old", n)
	}

	// availableModels and the managed deniedModels hold for what was found.
	managed := filepath.Join(t.TempDir(), "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	if err := os.WriteFile(managed, []byte(`{"deniedModels":["gemma3:4b"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, by = get(""); fmt.Sprint(by["ollama"].Models) != "[qwen3:8b]" {
		t.Errorf("denied: %v", by["ollama"].Models)
	}
	write(`"availableModels":["m","gemma3:4b"],`)
	if _, by = get(""); len(by["ollama"].Models) != 0 {
		t.Errorf("not available: %v", by["ollama"].Models)
	}

	// Off by the request (a project's setting) or by the person's.
	off := func(by map[string]api.ProviderModels) {
		t.Helper()
		if p := by["ollama"]; p.Reachable != nil || p.Detected != nil || p.Configured || len(p.Models) != 0 {
			t.Errorf("off: %+v", p)
		}
	}
	_, by = get("?detect=off")
	off(by)
	write(`"localModelDetection":false,`)
	_, by = get("?detect=now")
	off(by)
	if n := asked.Load(); n != 9 {
		t.Errorf("asked while it is off")
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models?detect=yes", nil))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "detect") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// What the person has set up is not looked for, nor another computer.
func TestLooksFor(t *testing.T) {
	builtin := config.BuiltinSettings().Providers
	for _, name := range []string{"ollama", "lmstudio", "vllm", "llamacpp"} {
		if !builtin[name].LooksFor() {
			t.Errorf("%s is not looked for", name)
		}
	}
	for name, change := range map[string]func(*config.ProviderSettings){
		"another computer": func(p *config.ProviderSettings) { p.BaseURL = "http://192.168.1.5:11434/v1" },
		"a key":            func(p *config.ProviderSettings) { p.APIKey = "k" },
		"headers":          func(p *config.ProviderSettings) { p.Headers = map[string]string{"X": "y"} },
	} {
		p := builtin["ollama"]
		if change(&p); p.LooksFor() {
			t.Errorf("looked for with %s", name)
		}
	}
	for name, p := range builtin {
		if p.LooksFor() && !p.Local {
			t.Errorf("%s is looked for", name)
		}
	}
}
