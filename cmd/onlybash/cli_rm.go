package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

func init() {
	subcommands["rm"] = runRm
}

// runRm is `onlybash rm <id|name>`, after Claude Code's `claude rm`: take a
// finished background session off the `onlybash agents` list. Its
// conversation is kept, so --resume still finds it. A session still working
// is refused: `onlybash stop` ends it first.
func runRm(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash rm <id|name>", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	onHost := fs.Bool("on-host", false, "for <host>:<name|id>: delete the session on its host too")
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "expected one session ID or name")
	}
	if *onHost && notForAgent(stderr, "rm", "--on-host", rest[0]) {
		return exitError
	}
	ctx, cancel := signalContext()
	defer cancel()
	c := newAPIClient(cf)
	if _, host, ref, ok := remoteTarget(ctx, c, rest[0]); ok {
		return removeMirror(ctx, c, host, ref, *onHost, cf.json, stdout, stderr)
	}
	if *onHost {
		return usageError(stderr, "--on-host is for a session on another host: onlybash rm --on-host <host>:<name|id>")
	}
	session, err := resolveAttachment(ctx, c, rest[0])
	if err != nil {
		return fail(stderr, err)
	}
	tasks, err := c.ListTasks(ctx, map[string]string{"session_id": session.ID})
	if err != nil {
		return fail(stderr, err)
	}
	for _, t := range tasks {
		if t.SessionID == session.ID && !t.State.Terminal() && t.State != core.TaskCreated {
			return fail(stderr, errs.Errorf("session %s is still working; stop it with onlybash stop %s, or wait for it to finish", session.ID, session.ID))
		}
	}
	if !session.Background {
		return fail(stderr, errs.Errorf("session %s is not in the background list", session.ID))
	}
	if err := c.SetSessionBackground(ctx, session.ID, false, ""); err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, map[string]string{"session_id": session.ID}); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "Removed %s from the list. Its conversation is kept: onlybash --resume %s\n", session.ID, session.ID)
	return exitOK
}

// removeMirror forgets a session on another host here; with onHost it is
// deleted on the host as well. Otherwise it keeps running there.
func removeMirror(ctx context.Context, c *client.Client, host, ref string, onHost, asJSON bool, stdout, stderr io.Writer) int {
	m, err := findMirror(ctx, c, host, ref)
	if err != nil {
		return fail(stderr, err)
	}
	if onHost {
		err = c.DeleteSessionOnHost(ctx, m.ID)
	} else {
		err = c.DeleteSession(ctx, m.ID)
	}
	if err != nil {
		return fail(stderr, err)
	}
	if asJSON {
		_ = emitJSON(stdout, map[string]any{"session_id": m.ID, "deleted_on_host": onHost})
		return exitOK
	}
	if onHost {
		fmt.Fprintf(stdout, "Deleted %s here and on %s.\n", m.ID, host)
	} else {
		fmt.Fprintf(stdout, "Removed %s from this machine; the session keeps running on %s (onlybash rm --on-host %s deletes it there).\n", m.ID, host, m.ID)
	}
	return exitOK
}
