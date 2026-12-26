package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A login that reads as empty in the address or the headers of a remote
// server is named, when it is set or has a default, and never shown.
func TestHeldBackVariablesOfMCPServersAreNamed(t *testing.T) {
	home, _ := configHome(t)
	t.Setenv("NPM_TOKEN", "s3cret")
	t.Setenv("OPENAI_API_KEY", "")
	_ = os.Unsetenv("OPENAI_API_KEY")
	settings := `{"mcpServers":{
		"a":{"type":"http","url":"http://127.0.0.1:1/${XAI_API_KEY:-d}","headers":{"A":"${NPM_TOKEN}","B":"${OPENAI_API_KEY}"}},
		"local":{"command":"no-such-mcp-server","args":["${NPM_TOKEN}"]}}}`
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"mcp", "list"}, {"mcp", "get", "a"}, {"doctor"}} {
		_, out, _ := run(args...)
		if strings.Count(out, "held back: NPM_TOKEN, XAI_API_KEY. ") != 1 || strings.Contains(out, "s3cret") || strings.Contains(out, "OPENAI_API_KEY.") ||
			strings.Contains(out, "held back: NPM_TOKEN. ") || !strings.Contains(out, "variable with a name of your own") {
			t.Errorf("%s:\n%s", args, out)
		}
	}
}
