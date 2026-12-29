package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDoctorLooksAtTheHosts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	old := hostsWait
	hostsWait = 2 * time.Second
	defer func() { hostsWait = old }()
	answers := func(f http.HandlerFunc) string {
		srv := httptest.NewServer(f)
		t.Cleanup(srv.Close)
		return srv.URL
	}
	held := make(chan struct{})
	silent := answers(func(http.ResponseWriter, *http.Request) { <-held })
	t.Cleanup(func() { close(held) }) // before the servers close
	hosts := map[string]any{
		"good": map[string]any{"url": answers(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"version":"v0.8.208","machine_id":"m","api_version":1,"capabilities":["sessions","events.stream"]}`))
		})},
		"locked":  map[string]any{"url": answers(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })},
		"silent":  map[string]any{"url": silent},
		"silent2": map[string]any{"url": silent},
		"off":     map[string]any{"url": "http://127.0.0.1:1"},
	}
	raw, _ := json.Marshal(map[string]any{"remoteHosts": hosts})
	if err := os.MkdirAll(filepath.Join(home, ".onlybash"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".onlybash", "settings.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	start := time.Now()
	issues := printHosts(t.Context(), &out)
	if took := time.Since(start); took > 3500*time.Millisecond {
		t.Errorf("one after the other: %s", took)
	}
	for _, want := range []string{"\nOther computers\n", "- good: ready, v0.8.208, answered in ", "- silent: unreachable (no answer within 2s)", "- off: unreachable (connection refused)", "`onlybash remote test off`"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	// A computer that is off is no fault of the installation.
	if len(issues) != 1 || !strings.Contains(issues[0], "onlybash remote login locked") {
		t.Errorf("issues %q", issues)
	}
}
