package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/sandbox"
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
		`{"apiAddr":"127.0.0.1:1"}`:               "cannot change apiAddr",
		`{"env":{"ONLYBASH_HOME":"/b"}}`:          "cannot change ONLYBASH_HOME in env",
		`{"env":{"A":"b"}}`:                       "newer OnlyBash server",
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

// Card #408: a command of the agent has no say in what runs beside its calls.
func TestSettingsHooksInACommand(t *testing.T) {
	t.Setenv(sandbox.InCommand, "1")
	for text, want := range map[string]string{
		`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"true"}]}]}}`: "hooks count only when you start OnlyBash yourself",
		`{"env":{"A":"s3cret"}}`: "env count only when you start OnlyBash yourself",
	} {
		if code, _, errOut := run("-p", "--server", "http://127.0.0.1:1", "--settings", text, "hi"); code == exitOK || !strings.Contains(errOut, want) || strings.Contains(errOut, "s3cret") {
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
