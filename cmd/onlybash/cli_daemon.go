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
	"path/filepath"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/termtext"
)

func init() {
	subcommands["daemon"] = runDaemonCmd
}

const daemonUsage = `usage: onlybash daemon <command>

  status            the same as onlybash status; exit code 1 when no daemon runs
  stop              stop the daemon, as onlybash stop does
  logs              the daemon's log, as onlybash logs shows it
  ensure [--json]   start this user's daemon if it is not running; print its url, version and pid
  new-state         keep a damaged list of conversations (daemon/state.json) under another name, so that the
                    daemon starts again, with an empty one; a file that is not damaged stays
  key               print the daemon's control key (only into a pipe, for SSH hosts; never on a terminal)

ensure and key are for remote hosts reached over SSH (settings remoteHosts.<name>.ssh):
the local daemon runs them on the remote machine.`

func runDaemonCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || wantsHelp(args) { // `daemon ensure --help` starts nothing
		fmt.Fprintln(stdout, daemonUsage)
		return exitOK
	}
	switch args[0] {
	case "status", "stop", "logs": // Claude Code's names
		if len(args) > 1 {
			return usageError(stderr, "onlybash daemon %s takes no arguments: %s has some", args[0], "onlybash "+args[0])
		}
		if args[0] == "status" && !daemonManager().Status(context.Background()).Running {
			_ = runStatus(nil, stdout, stderr)
			return exitError
		}
		return subcommands[args[0]](nil, stdout, stderr)
	case "ensure":
		asJSON := len(args) > 1 && args[1] == "--json"
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		mgr := daemonManager()
		c, lock, err := mgr.Connect(ctx, "ssh")
		if err != nil {
			return fail(stderr, err)
		}
		if upgradeDaemon(ctx, mgr, c, lock, stderr) != c {
			// Another one runs now, and it has another address.
			if _, lock, err = mgr.Connect(ctx, "ssh"); err != nil {
				return fail(stderr, err)
			}
		}
		if asJSON {
			if err := emitJSON(stdout, map[string]any{"url": lock.URL, "version": lock.Version, "pid": lock.PID, "socket": lock.Socket}); err != nil {
				return fail(stderr, err)
			}
			return exitOK
		}
		fmt.Fprintf(stdout, "daemon %s (pid %d, %s)\n", lock.URL, lock.PID, lock.Version)
		return exitOK
	case "new-state":
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		mgr := daemonManager()
		if mgr.Status(ctx).Running {
			return fail(stderr, errs.Errorf("the daemon is running, so its list of conversations is not damaged; nothing was changed"))
		}
		aside, err := store.SetDamagedAside(filepath.Join(mgr.Home, "daemon", "state.json"))
		if err != nil {
			return fail(stderr, err)
		}
		fmt.Fprintf(stdout, "The damaged list of conversations is kept as %s.\nThe next onlybash starts with an empty list.\n", aside)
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
