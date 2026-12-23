package main

// onlybash daemon (PRD-013): what an SSH host's bootstrap runs on the
// remote machine. `ensure` starts the per-user daemon there if needed and
// says where it listens; `key` prints its control key, only into a pipe
// (the SSH channel), never onto a terminal.

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jymchng/onlybash/internal/termtext"
)

func init() {
	subcommands["daemon"] = runDaemonCmd
}

const daemonUsage = `usage: onlybash daemon <command>

  ensure [--json]   start this user's daemon if it is not running; print its url, version and pid
  key               print the daemon's control key (only into a pipe, for SSH hosts; never on a terminal)

These are for remote hosts reached over SSH (settings remoteHosts.<name>.ssh):
the local daemon runs them on the remote machine. 'onlybash status' shows the
daemon for people.`

func runDaemonCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || wantsHelp(args) { // `daemon ensure --help` starts nothing
		fmt.Fprintln(stdout, daemonUsage)
		return exitOK
	}
	switch args[0] {
	case "ensure":
		asJSON := len(args) > 1 && args[1] == "--json"
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		mgr := daemonManager()
		_, lock, err := mgr.Connect(ctx, "ssh")
		if err != nil {
			return fail(stderr, err)
		}
		if asJSON {
			if err := emitJSON(stdout, map[string]any{"url": lock.URL, "version": lock.Version, "pid": lock.PID}); err != nil {
				return fail(stderr, err)
			}
			return exitOK
		}
		fmt.Fprintf(stdout, "daemon %s (pid %d, %s)\n", lock.URL, lock.PID, lock.Version)
		return exitOK
	case "key":
		if isTerminal(os.Stdout) && isStdout(stdout) {
			return usageError(stderr, "onlybash daemon key prints the control key only into a pipe (an SSH host reads it); it is in %s", daemonManager().KeyPath())
		}
		key, err := daemonManager().ControlKey()
		if err != nil {
			return fail(stderr, err)
		}
		fmt.Fprintln(stdout, key)
		return exitOK
	}
	return usageError(stderr, "unknown daemon command %q%s\n\n%s", args[0], didYouMean("daemon", args[0]), daemonUsage)
}

// isStdout reports whether w is this process's own standard output.
func isStdout(w io.Writer) bool {
	f, ok := termtext.File(w)
	return ok && f == os.Stdout
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
