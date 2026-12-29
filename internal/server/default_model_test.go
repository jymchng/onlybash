package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// Without a model in the settings a new conversation gets the first one that
// can hold it, not a model for vectors or sound that the provider happens to
// list before (card #510).
func TestDefaultModelHoldsAConversation(t *testing.T) {
	for list, want := range map[string]string{
		"text-embedding-3-small whisper-1 gpt-6-luna gpt-6": "gpt-6-luna",
		"nomic-embed-text:latest llama3.2:3b":               "llama3.2:3b",
		"b a":                                               "b",
		"my-embedder":                                       "my-embedder", // the only one: the person set it up
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			var ids []string
			for _, id := range strings.Fields(list) {
				ids = append(ids, fmt.Sprintf(`{"id":%q}`, id))
			}
			fmt.Fprintf(w, `{"object":"list","data":[%s]}`, strings.Join(ids, ","))
		}))
		home := t.TempDir()
		t.Setenv("ONLYBASH_HOME", home)
		settings := fmt.Sprintf(`{"provider":"p","providers":{"p":{"api":"openai","auth":"none","discoverModels":true,"baseUrl":%q}}}`, srv.URL)
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		got, err := newProviderSet(&Server{Config: cfg}).defaultModel(context.Background(), "")
		srv.Close()
		if err != nil || got != want {
			t.Errorf("%s: %q, want %q (%v)", list, got, want, err)
		}
	}
}
