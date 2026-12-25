package config

import (
	"path/filepath"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/mcp"
)

// KeyFiles are the files in the OnlyBash home that hold keys and sign-ins:
// sandboxed commands do not see them, and the agent reads none unasked.
func KeyFiles(home string) []string {
	files := []string{
		filepath.Join(home, "daemon", "control.key"), // daemon.Manager.KeyPath
		filepath.Join(home, auth.FileName),
		filepath.Join(home, mcp.MCPAuthFileName),
		filepath.Join(home, "plugins", "options.json"),
	}
	if aside, err := filepath.Glob(filepath.Join(home, auth.FileName+auth.Damaged+"*")); err == nil {
		files = append(files, aside...)
	}
	return files
}
