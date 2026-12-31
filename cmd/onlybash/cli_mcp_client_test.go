package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
)

func TestMCPAddWithOwnClient(t *testing.T) {
	_, project := configHome(t)
	const secret = "s3cret-of-the-client"
	t.Setenv("MCP_CLIENT_SECRET", secret)
	auth := filepath.Join(config.Home(), mcp.MCPAuthFileName)
	var said strings.Builder
	do := func(want int, args ...string) string {
		t.Helper()
		code, out, errOut := run(args...)
		said.WriteString(out + errOut)
		if code != want {
			t.Errorf("%v: %d %s %s", args, code, out, errOut)
		}
		return out + errOut
	}
	kept := func(want bool) {
		t.Helper()
		if b, _ := os.ReadFile(auth); strings.Contains(string(b), secret) != want {
			t.Errorf("secret stored: %v, want %v", !want, want)
		}
	}
	const address = "http://127.0.0.1:1/mcp"
	do(exitOK, "mcp", "add", "--transport", "http", "--client-id", "me", "--client-secret", "--callback-port", "8080", "one", address)
	kept(true)
	if out := do(exitOK, "mcp", "get", "one"); !strings.Contains(out, `"clientId": "me"`) || !strings.Contains(out, `"callbackPort": 8080`) || !strings.Contains(out, "a client secret is stored") {
		t.Errorf("get: %s", out)
	}
	do(exitOK, "mcp", "list")
	if out := do(exitOK, "mcp", "logout", "one"); !strings.Contains(out, "client secret is deleted too") {
		t.Errorf("logout: %s", out)
	}
	kept(false)
	do(exitOK, "mcp", "remove", "one")

	// As the page has it: the flag after the JSON, "oauth" and no "auth".
	do(exitOK, "mcp", "add-json", "two", `{"type":"http","url":"`+address+`","oauth":{"clientId":"me","callbackPort":8080}}`, "--client-secret")
	kept(true)
	// Without the flag the client has no secret any more.
	do(exitOK, "mcp", "remove", "two")
	do(exitOK, "mcp", "add", "-t", "http", "two", address, "--client-id", "me")
	kept(false)
	do(exitOK, "mcp", "add", "-s", "project", "-t", "http", "two", address, "--client-id", "me", "--client-secret")
	kept(true)
	do(exitOK, "mcp", "remove", "-s", "project", "two") // the local one hides it
	kept(false)

	t.Setenv("MCP_OAUTH_CALLBACK_PORT", "7070")
	do(exitOK, "mcp", "add", "-t", "http", "three", address, "--client-id", "me")
	if c, _ := config.MCPEntry(project, "three"); c.OAuth == nil || c.OAuth.CallbackPort != 7070 || !c.OAuthEnabled() {
		t.Errorf("%+v", c.OAuth)
	}

	for _, args := range [][]string{
		{"--client-secret=" + "abc", "--client-id", "me", "x", address},
		{"--client-secret", "x", address},
		{"--client-id", "me", "x", "npx", "server"},
		{"--callback-port", "0", "x", address},
		{"--callback-port", "70000", "x", address},
	} {
		do(exitUsage, append([]string{"mcp", "add"}, args...)...)
	}
	do(exitUsage, "mcp", "add-json", "x", `{"url":"`+address+`","oauth":{"clientId":"me","client_secret":"`+secret+`"}}`)
	do(exitError, "mcp", "add-json", "x", `{"url":"`+address+`","oauth":{"authServerMetadataUrl":"http://a/m"}}`)
	if _, ok := config.MCPEntry(project, "x"); ok {
		t.Error("a refused server was added")
	}
	kept(false)
	if strings.Contains(said.String(), secret) || strings.Contains(said.String(), "abc") {
		t.Errorf("the secret is shown: %s", said.String())
	}
	_ = filepath.WalkDir(project, func(path string, d os.DirEntry, err error) error {
		if b, _ := os.ReadFile(path); err == nil && strings.Contains(string(b), secret) {
			t.Errorf("%s has the secret", path)
		}
		return nil
	})
}
