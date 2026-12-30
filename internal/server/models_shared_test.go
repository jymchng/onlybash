package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
)

// Turns that start together ask a provider once for what it offers, and one
// that does not answer holds up no turn of another provider.
func TestModelListsAskedOnce(t *testing.T) {
	var asked atomic.Int64
	serve := func(before func(*http.Request)) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			before(r)
			fmt.Fprint(w, `{"data":[{"id":"m1"}]}`)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	reached := make(chan struct{}, 1)
	fast := serve(func(*http.Request) { asked.Add(1); time.Sleep(20 * time.Millisecond) })
	stuck := serve(func(r *http.Request) { reached <- struct{}{}; <-r.Context().Done() })

	srv, _ := executorHarness(t, nil)
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	// The request that is stuck ends by itself after 4 seconds, and a busy
	// Windows runner took longer than that to have the others read the settings
	// a hundred times. With a minute it still ends first if they wait for it.
	t.Setenv("ONLYBASH_GATEWAY_MODEL_DISCOVERY_TIMEOUT_MS", "60000")
	provider := `{"api":"openai","auth":"none","discoverModels":true,"baseUrl":%q}`
	settings := fmt.Sprintf(`{"providers":{"fast":`+provider+`,"stuck":`+provider+`}}`, fast, stuck)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	srv.Config = cfg
	p := newProviderSet(srv)
	list := func(ctx context.Context, name string) ([]string, error) {
		pc, err := p.config().ProviderConfigFor(name, "")
		if err != nil {
			return nil, err
		}
		return p.list(ctx, name, pc)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	held := make(chan error, 1)
	go func() { _, err := list(ctx, "stuck"); held <- err }()
	<-reached

	began := time.Now()
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if ids, err := list(context.Background(), "fast"); err != nil || len(ids) != 1 {
				t.Errorf("list = %v, %v", ids, err)
			}
		})
	}
	wg.Wait()
	if n := asked.Load(); n != 1 {
		t.Errorf("the provider was asked %d times", n)
	}
	select {
	case err := <-held:
		t.Fatalf("the other provider's request ended first, within %s: %v", time.Since(began), err)
	default:
	}
	cancel()
	if err := <-held; err == nil {
		t.Error("a cancelled request counts as an answer")
	}
	if _, kept := p.lists["stuck"]; kept {
		t.Error("what a turn gave up on was kept as the provider's answer")
	}
}
