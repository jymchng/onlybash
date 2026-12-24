package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jymchng/onlybash/internal/client"
)

// ForgetSession deletes the session of a --no-session-persistence run with
// all it holds: its tasks and events, which keep the prompt and the answer,
// its subagents and its shells. The daemon stops what still runs first. It
// uses its own context, so the person's ctrl+c does not stop it.
func ForgetSession(c *client.Client, sessionID string, stderr io.Writer) {
	if stderr == nil {
		stderr = os.Stderr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := c.DeleteSession(ctx, sessionID); err != nil && !client.IsNotFound(err) {
		fmt.Fprintf(stderr, "warning: --no-session-persistence: session %s was not deleted: %v\n", sessionID, err)
	}
}

// forgetRun is ForgetSession for the session task taskID runs in. A new
// conversation gets its session as the task starts, so it may not be known
// yet when the run is interrupted.
func forgetRun(opts *Options, sessionID, taskID string) {
	for wait := time.Now().Add(3 * time.Second); sessionID == ""; time.Sleep(20 * time.Millisecond) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		t, err := opts.Client.GetTask(ctx, taskID)
		cancel()
		if err == nil {
			sessionID = t.SessionID
		}
		if client.IsNotFound(err) || (sessionID == "" && time.Now().After(wait)) {
			return
		}
	}
	ForgetSession(opts.Client, sessionID, opts.Err)
}
