package client

import (
	"net/http"
	"os"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// sayProgram marks a request of a client that a command, a hook or an MCP
// server of OnlyBash started. The daemon looks for itself where it can: this
// is for the systems and connections where it cannot.
func sayProgram(req *http.Request) {
	if os.Getenv(sandbox.InCommand) != "" {
		calls.SetHeader(req.Header, core.ProgramHeader, "1")
	}
}
