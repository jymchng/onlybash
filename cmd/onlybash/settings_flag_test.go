package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
)

// What --settings cannot do is said before anything runs.
func TestSettingsFlagSaysWhatItCannotDo(t *testing.T) {
	configHome(t)
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"capabilities":["sessions"]}`))
	}))
	defer old.Close()
	for text, want := range map[string]string{
		`{"env":{"A":"b"}}`:                       "cannot change env",
		`{"nosuch":1}`:                            "unknown field nosuch",
		`{"permissions":{"ask":["Bash(ls)"]}}`:    "newer OnlyBash server",
		`{"sandbox":{"mode":"read-only"}}`:        "newer OnlyBash server",
		`{"permissions":{"defaultMode":"bogus"}}`: "not a permission mode",
	} {
		if code, _, errOut := run("-p", "--server", old.URL, "--settings", text, "hi"); code == exitOK || !strings.Contains(errOut, want) {
			t.Errorf("%s: %d %q", text, code, errOut)
		}
	}
}

func TestFlagServers(t *testing.T) {
	servers := map[string]mcp.ServerConfig{"a": {Command: "one"}, "b": {Command: "two"}}
	got, err := flagServers(`{"b":{"command":"mine"}}`, servers, false)
	if err != nil || !strings.Contains(got, "one") || !strings.Contains(got, "mine") || strings.Contains(got, "two") {
		t.Errorf("%s %v", got, err)
	}
	if got, _ := flagServers("", servers, true); got != "" {
		t.Errorf("with --strict-mcp-config: %s", got)
	}
}
