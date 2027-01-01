package client

import (
	"net/http"
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// sayProgram marks a request of a client that a command, a hook or an MCP
// server of OnlyBash started. The daemon looks for itself where it can: this
// is for the systems and connections where it cannot.
func sayProgram(req *http.Request) {
	if knownProgram() {
		calls.SetHeader(req.Header, core.ProgramHeader, "1")
	}
}

func knownProgram() bool { return os.Getenv(sandbox.InCommand) != "" }

// TakenForProgram is for the person when the daemon took this program for one
// that a command, a hook or an MCP server started, and nothing here says so:
// a terminal with a lower limit than the daemon looks like that.
func (r *TaskRef) TakenForProgram() string {
	if !r.FromProgram || knownProgram() {
		return ""
	}
	return "OnlyBash takes this program for one that the agent started: what is typed here does not count as your word in auto mode and decides nothing in your other conversations, where it runs in plan mode only. If you started it yourself, run `onlybash restart` in this terminal and start again."
}

// WithoutFlags says which flags of a program's prompt were left out, "" for none.
func (r *TaskRef) WithoutFlags() string {
	if len(r.LeftOut) == 0 {
		return ""
	}
	return "left out, because a program that an agent started may not allow itself more in a conversation that it did not begin: " + strings.Join(r.LeftOut, ", ")
}
