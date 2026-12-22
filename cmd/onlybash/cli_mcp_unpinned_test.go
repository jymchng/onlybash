package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Approving a server whose package has no exact version works and warns.
func TestMCPApproveWarnsUnpinned(t *testing.T) {
	_, project := configHome(t)
	body := `{"mcpServers":{"loose":{"command":"npx","args":["-y","some-server"]},"fixed":{"command":"npx","args":["-y","some-server@1.2.3"]}}}`
	if err := os.WriteFile(filepath.Join(project, ".mcp.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, warns := range map[string]bool{"loose": true, "fixed": false} {
		code, out, errOut := run("mcp", "approve", name)
		if code != exitOK || !strings.Contains(out, "Approved") || strings.Contains(errOut, "no exact version for some-server") != warns {
			t.Errorf("%s: %d\n%s\n%s", name, code, out, errOut)
		}
	}
}
