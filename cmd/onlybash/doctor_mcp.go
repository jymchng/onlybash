package main

import (
	"fmt"
	"io"
	"os"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
)

// printUnsetMCP names the variables that MCP servers refer to and that are
// not set or held back. It is no issue: the servers start.
func printUnsetMCP(w io.Writer, dir string) {
	entries, _ := config.MCPEntries(dir)
	head := "\nMCP servers\n"
	for i := range entries {
		e := &entries[i]
		if e.Config.Disabled {
			continue
		}
		_, unset := e.Config.Expanded(os.LookupEnv)
		for _, note := range []string{mcp.UnsetNote(unset), mcp.HeldBackNote(e.Config.HeldBack(os.LookupEnv))} {
			if note != "" {
				fmt.Fprintf(w, "%s- %s: %s\n", head, e.Name, note)
				head = ""
			}
		}
	}
}
