package main

import (
	"fmt"
	"io"
	"os"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
)

// printUnsetMCP names the variables that MCP servers refer to and that are
// not set. It is no issue: the servers start.
func printUnsetMCP(w io.Writer, dir string) {
	entries, _ := config.MCPEntries(dir)
	head := "\nMCP servers\n"
	for i := range entries {
		e := &entries[i]
		_, unset := e.Config.Expanded(os.LookupEnv)
		if note := mcp.UnsetNote(unset); note != "" && !e.Config.Disabled {
			fmt.Fprintf(w, "%s- %s: %s\n", head, e.Name, note)
			head = ""
		}
	}
}
