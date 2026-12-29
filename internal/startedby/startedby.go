// Package startedby says whether OnlyBash started this very program: as a
// command of the agent, a hook or an MCP server, or below one. Such a program
// does not decide for the person.
package startedby

import (
	"os"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// Limited reports that this process has the limit that a daemon gave to what it
// starts, which stays when the daemon is gone. A test that acts as a person
// replaces it, as an agent may run that test.
var Limited = limited

// Daemon asks the daemon that runs for this home who this process is. It
// starts none, and is false when none answers.
var Daemon = func() bool { return false }

// Marked is what this process sees by itself, without asking.
func Marked() bool { return os.Getenv(sandbox.InCommand) != "" || Limited() }

// Agent reports a program that OnlyBash started. It is for the moment in which
// something is decided for good.
func Agent() bool { return Marked() || Daemon() }

// Refusal is the error for a decision that Agent has refused.
func Refusal() error {
	return errs.Errorf("nothing is changed: only you can do this, and OnlyBash takes this program for one that the agent started. If you started it yourself, run `onlybash restart` in a terminal of your own and start again")
}
