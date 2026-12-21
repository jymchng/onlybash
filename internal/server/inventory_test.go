package server

// Route inventory (PRD-036): every route the assembled API serves, pinned as a
// golden file so a later change that silently removes one is a test failure.
// Run with -update to rewrite after an intentional change, and explain the diff
// in the PRD that caused it.

import (
	"bytes"
	"context"
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

var updateInventory = flag.Bool("update", false, "rewrite inventory golden files")

func TestRouteInventory(t *testing.T) {
	srv, err := New(context.Background(), testConfig(t), Options{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	router, ok := srv.Handler().(chi.Routes)
	if !ok {
		t.Fatal("the assembled handler is not a chi router")
	}
	var routes []string
	if err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes = append(routes, method+" "+route)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(routes)
	goldenInventory(t, filepath.Join("testdata", "inventory.golden"), routes)
}

func goldenInventory(t *testing.T, path string, lines []string) {
	t.Helper()
	data := []byte(strings.Join(lines, "\n") + "\n")
	if *updateInventory {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (run go test ./internal/server -run TestRouteInventory -update)", path, err)
	}
	if !bytes.Equal(data, want) {
		t.Fatalf("route inventory changed; run -update and explain the diff in the PRD that changed it:\n--- got\n%s\n--- want\n%s", data, want)
	}
}
