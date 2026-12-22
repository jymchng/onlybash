package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
)

// TestMCPLogoutAndLoginUsage: the auth subcommands are wired, report usage
// without an argument, and logout clears a stored token (no secret printed).
func TestMCPLogoutAndLoginUsage(t *testing.T) {
	home, project := configHome(t)
	_ = project

	// Usage without a name.
	if code, _, errb := run("mcp", "login"); code != exitUsage || !strings.Contains(errb, "usage:") {
		t.Fatalf("login usage: code %d err %q", code, errb)
	}
	if code, _, errb := run("mcp", "logout"); code != exitUsage || !strings.Contains(errb, "usage:") {
		t.Fatalf("logout usage: code %d err %q", code, errb)
	}

	// Add an oauth server to the user settings.
	if code, _, errb := run("config", "set", "mcpServers.remote", `{"type":"http","url":"https://mcp.example","auth":"oauth"}`); code != exitOK {
		t.Fatalf("config set: %d %s", code, errb)
	}

	// A stored token appears as signed in; logout clears it.
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	authFile := filepath.Join(home, "mcp-auth.json")
	if err := os.WriteFile(authFile, []byte(`{"servers":{"remote":{"access_token":"secret-xyz"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errb := run("mcp", "logout", "remote")
	if code != exitOK || !strings.Contains(out, `Signed out of "remote"`) {
		t.Fatalf("logout: %d %q %q", code, out, errb)
	}
	if strings.Contains(out, "secret-xyz") {
		t.Fatalf("logout leaked the token: %q", out)
	}
	data, _ := os.ReadFile(authFile)
	if strings.Contains(string(data), "secret-xyz") {
		t.Fatalf("token not removed from store: %s", data)
	}
	// Logging out again is a no-op that says so.
	if code, out, _ := run("mcp", "logout", "remote"); code != exitOK || !strings.Contains(out, "No stored token") {
		t.Fatalf("second logout: %d %q", code, out)
	}
	// Login to a non-oauth server is refused with a clear reason.
	run("config", "set", "mcpServers.plain", `{"command":"echo"}`)
	if code, _, errb := run("mcp", "login", "plain"); code != exitError || !strings.Contains(errb, "does not use OAuth") {
		t.Fatalf("login non-oauth: %d %q", code, errb)
	}
}

// S68-10: mcp add --tool-loading writes the setting in every scope and
// refuses other values; mcp list shows it.
func TestMCPAddToolLoading(t *testing.T) {
	home, project := configHome(t)
	for _, c := range []struct {
		file string
		args []string
	}{
		{filepath.Join(home, "settings.json"), []string{"-s", "user", "--tool-loading", "on-demand", "u", "no-such-mcp-server"}},
		{filepath.Join(project, ".onlybash", "settings.local.json"), []string{"--tool-loading=on-demand", "l", "no-such-mcp-server"}},
		{filepath.Join(project, ".mcp.json"), []string{"-s", "project", "p", "http://127.0.0.1:1/", "--tool-loading", "on-demand"}},
	} {
		if code, _, errb := run(append([]string{"mcp", "add"}, c.args...)...); code != exitOK {
			t.Fatalf("%v: %d %s", c.args, code, errb)
		}
		data, _ := os.ReadFile(c.file)
		if !strings.Contains(strings.ReplaceAll(string(data), " ", ""), `"toolLoading":"on-demand"`) {
			t.Errorf("%s: %s", c.file, data)
		}
	}
	if code, _, errb := run("mcp", "add", "--tool-loading", "lazy", "x", "cmd"); code == exitOK || !strings.Contains(errb, "toolLoading") {
		t.Fatalf("invalid value: %d %s", code, errb)
	}
	if got := describeState(mcp.Status{State: mcp.StateConnected, ToolLoading: mcp.LoadOnDemand}); !strings.Contains(got, "on-demand") {
		t.Fatalf("mcp list shows %q", got)
	}
}
