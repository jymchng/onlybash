package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/server"
)

const respawnUsage = `Usage:
  onlybash respawn ID     Restart a background session, running or stopped
  onlybash respawn --all  Restart every session that is working

A session that was stopped is on the list of onlybash agents again and waits for
a message. In one that is working, the turn is stopped and a new one goes on
from the saved conversation. The sessions run in the daemon: for a new onlybash
binary run onlybash restart first.`

func init() { subcommands["respawn"] = runRespawn }

// continuePrompt starts the turn that takes the place of a stopped one.
const continuePrompt = "This session was restarted in the middle of your work. Go on where you left off."

// runRespawn is `onlybash respawn`.
func runRespawn(args []string, stdout, stderr io.Writer) int {
	if wantsHelp(args) {
		fmt.Fprintln(stdout, respawnUsage)
		return exitOK
	}
	fs := flag.NewFlagSet("onlybash respawn", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	all := fs.Bool("all", false, "every session that is working")
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if *all == (len(rest) == 1) || len(rest) > 1 {
		return usageError(stderr, "respawn: expected one session ID, or --all\n\n%s", respawnUsage)
	}
	ctx, cancel := signalContext()
	defer cancel()
	c := newAPIClient(cf)
	sessions, err := c.ListSessions(ctx, nil)
	if err != nil {
		return fail(stderr, err)
	}
	var restarted []string
	for _, s := range sessions {
		if s.Remote != nil || !*all && s.ID != rest[0] {
			continue
		}
		last, running, err := rootTasks(ctx, c, s.ID)
		if err != nil {
			return fail(stderr, err)
		}
		if *all && len(running) == 0 {
			continue
		}
		if last == nil && !s.Background {
			return fail(stderr, errs.Errorf("%s has no conversation to go on with", s.ID))
		}
		if last != nil && last.Metadata[core.MetaWorkflowRunID] != "" && len(running) > 0 {
			if *all {
				fmt.Fprintf(stderr, "%s is left alone: goal-max drives it (onlybash goal-max pause, resume)\n", s.ID)
				continue
			}
			return fail(stderr, errs.Errorf("%s is driven by goal-max: use onlybash goal-max pause and resume", s.ID))
		}
		if err := respawn(ctx, c, s, last, running); err != nil {
			return fail(stderr, errs.Errorf("restart %s: %w", s.ID, err))
		}
		restarted = append(restarted, s.ID)
		if !cf.json {
			does := "waits for a message"
			if len(running) > 0 {
				does = "goes on with its work"
			}
			fmt.Fprintf(stdout, "Restarted session %s; it %s. Open it with: onlybash attach %s\n", s.ID, does, s.ID)
		}
	}
	switch {
	case cf.json:
		if err := emitJSON(stdout, map[string]any{"session_ids": append([]string{}, restarted...)}); err != nil {
			return fail(stderr, err)
		}
	case len(restarted) == 0 && *all:
		fmt.Fprintln(stdout, "No session is working.")
	}
	if len(restarted) == 0 && !*all {
		return fail(stderr, errs.Errorf("no session matching %q. Run 'onlybash agents' to list sessions", rest[0]))
	}
	return exitOK
}

// rootTasks are a session's newest turn and those that are not over.
func rootTasks(ctx context.Context, c *client.Client, id string) (last *core.Task, running []*core.Task, err error) {
	tasks, err := c.ListTasks(ctx, map[string]string{"session_id": id})
	if err != nil {
		return nil, nil, err
	}
	for _, t := range tasks {
		if t.SessionID != id || t.ParentTaskID != "" {
			continue
		}
		if last == nil || !t.CreatedAt.Before(last.CreatedAt) {
			last = t
		}
		if !t.State.Terminal() {
			running = append(running, t)
		}
	}
	return last, running, nil
}

// respawn stops what runs in s, puts it on the background list and, where a
// turn was cut off, starts one that goes on. That turn has the flags of the
// one before it, so it may do no more than that one.
func respawn(ctx context.Context, c *client.Client, s *core.Session, last *core.Task, running []*core.Task) error {
	for _, t := range running {
		if err := c.CancelTask(ctx, t.ID); err != nil && !client.IsConflict(err) {
			return err
		}
	}
	for _, t := range running {
		if err := waitOver(ctx, c, t.ID); err != nil {
			return err
		}
	}
	if err := c.SetSessionBackground(ctx, s.ID, true, ""); err != nil {
		return err
	}
	if len(running) == 0 {
		return nil
	}
	meta := server.NextTurnMetadata(last)
	for _, k := range []string{"skip_critical_rm", "no_approval_queue"} {
		delete(meta, k) // in the background it asks (PRD-075), and somebody may answer later
	}
	meta["interactive"], meta["unattended"] = "true", "true"
	exec := last.Execution
	exec.PermissionMode = s.PermissionMode // as it is now, not as that turn began
	if exec.PermissionMode == "" {
		exec.PermissionMode = last.Execution.PermissionMode
	}
	_, err := c.SubmitTask(ctx, last.AgentID, client.TaskSubmit{Input: continuePrompt, SessionID: s.ID, Execution: &exec, Metadata: meta}, "")
	return err
}

// waitOver waits until a cancelled turn has ended, so the next one starts from
// all it wrote.
func waitOver(ctx context.Context, c *client.Client, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for {
		t, err := c.GetTask(ctx, id)
		if err != nil {
			return err
		}
		if t.State.Terminal() {
			return nil
		}
		select {
		case <-ctx.Done():
			return errs.Errorf("its turn does not end: %w", ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}
