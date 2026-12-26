package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mcp list, mcp get and doctor name a variable that is not set, and not one
// that the settings set.
func TestUnsetVariablesOfMCPServersAreNamed(t *testing.T) {
	home, _ := configHome(t)
	settings := `{"env":{"OB_THERE":"s3cret"},"mcpServers":{
		"a":{"command":"no-such-mcp-server","args":["${OB_GONE}","${OB_THERE}"]},
		"off":{"command":"x","args":["${OB_OFF}"],"disabled":true}}}`
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"mcp", "list"}, {"mcp", "get", "a"}, {"doctor"}} {
		_, out, _ := run(args...)
		if !strings.Contains(out, "not set: OB_GONE. ") || strings.Contains(out, "s3cret") || strings.Contains(out, "not set: OB_OFF") {
			t.Errorf("%s:\n%s", args, out)
		}
	}
}
