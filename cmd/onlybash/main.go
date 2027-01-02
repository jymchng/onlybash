// Command onlybash is the single binary for the OnlyBash autonomous agent
// infrastructure: API server, one-shot runner, interactive client and
// management commands.
package main

import (
	"fmt"
	"os"
	"runtime/debug"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/ownshell"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/workflow/script"
	"github.com/jymchng/onlybash/internal/workflow/script/engine"
)

// Build metadata, injected via -ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	// Before anything else: this process is about to confine itself.
	if len(os.Args) > 1 && os.Args[1] == sandbox.HelperArg {
		os.Exit(sandbox.RunHelper(os.Args[2:]))
	}
	// This process only runs a person's "!" command.
	if len(os.Args) > 1 && os.Args[1] == ownshell.Arg {
		os.Exit(ownshell.Main(os.Args[2:]))
	}
	// This process only runs a workflow's script (PRD-081).
	if len(os.Args) == 2 && os.Args[1] == script.EngineArg {
		os.Exit(engine.Main(os.Stdin, os.Stdout))
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		version = versionOf(version, info)
	}
	account.TakeEnv()
	os.Exit(runCLI(os.Args[1:], termtext.Terminal(os.Stdout), termtext.Terminal(os.Stderr)))
}

// serverMain runs the HTTP server and returns a process exit code. It is
// assigned to the CLI dispatcher so the API server does not need to depend on
// the CLI package.
func serverMain(args []string) int {
	if err := runServer(args); err != nil {
		fmt.Fprintln(os.Stderr, "onlybash server:", err)
		return 1
	}
	return 0
}

//go:noinline
func buildInfo() string {
	return fmt.Sprintf("onlybash %s (commit %s, built %s)", version, commit, date)
}
