package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// A run knows the window that the provider's list names, also when nothing
// asked for the list before and the agent names no provider.
func TestContextWindowFromTheList(t *testing.T) {
	list := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"small-1-20260101","max_input_tokens":200000},{"id":"big-1","max_input_tokens":1000000},{"id":"mute"}]}`)
	}))
	defer list.Close()
	srv, _ := executorHarness(t, nil)
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	writeSettings(t, config.Home(), fmt.Sprintf(`{"provider":"p","model":"big-1","providers":{"p":{"api":"openai","auth":"none","discoverModels":true,"baseUrl":%q}}}`, list.URL))
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	srv.Config = cfg
	p := newProviderSet(srv)
	for id, want := range map[string]int{"small-1": 200_000, "small-1-20260101": 200_000, "small": 0, "big-1": 1_000_000, "mute": 0, "other": 0} {
		if got := p.contextWindow(t.Context(), "", id); got != want {
			t.Errorf("%s: %d, want %d", id, got, want)
		}
	}
	t.Setenv("ONLYBASH_DISABLE_1M_CONTEXT", "1")
	if got := p.contextWindow(t.Context(), "p", "big-1"); got != 200_000 {
		t.Errorf("held at %d", got)
	}
}
