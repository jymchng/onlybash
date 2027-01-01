package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jymchng/onlybash/internal/client"
)

// stopWait bounds the requests of a print-mode command that was stopped.
const stopWait = 5 * time.Second

// submitQuiet is how long a print-mode command waits for a busy server before
// it says so.
const submitQuiet = 10 * time.Second

// lostOutput ends a stream-json run whose lines nobody can read any more: a
// closed pipe, a full disk.
type lostOutput struct{ error }

func (l *lostOutput) Unwrap() error { return l.error }

// submitPrinted starts a print-mode turn. When ctx ends meanwhile the answer
// is still waited for: a turn that has begun needs its id to be stopped.
func submitPrinted(ctx context.Context, o *Options, t client.TaskSubmit) (*client.TaskRef, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	send, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(stopWait, cancel) })()
	defer time.AfterFunc(submitQuiet, func() {
		fmt.Fprintln(errOut(o), "onlybash: still waiting for the server to take the prompt")
	}).Stop()
	ref, err := o.Client.SubmitTask(send, o.AgentID, t, "")
	if err == nil {
		if text := ref.TakenForProgram(); text != "" {
			fmt.Fprintln(errOut(o), "onlybash: "+text)
		}
		if text := ref.WithoutFlags(); text != "" {
			fmt.Fprintln(errOut(o), "onlybash: "+text)
		}
	}
	return ref, err
}

// stopPrinted ends the turns of a print-mode command that was itself stopped,
// with the subagents and background commands they started, as Claude Code
// does: nobody is left to see what they do next.
func stopPrinted(ctx context.Context, o *Options, turns ...string) {
	if ctx.Err() == nil || len(turns) == 0 {
		return
	}
	w := errOut(o)
	send, cancel := context.WithTimeout(client.WithoutRecovery(context.WithoutCancel(ctx)), stopWait)
	defer cancel()
	why := "interrupted"
	if errors.As(context.Cause(ctx), new(*lostOutput)) {
		why = "the output cannot be written"
	}
	if err := stopTurns(send, o.Client, turns); err != nil {
		fmt.Fprintf(w, "onlybash: %s, but not all work was stopped and it may go on (`onlybash agents` shows it): %v\n", why, err)
		return
	}
	fmt.Fprintf(w, "onlybash: %s; the turn was stopped\n", why)
}

func errOut(o *Options) io.Writer {
	if o.Err != nil {
		return o.Err
	}
	return os.Stderr
}

// stopTurns cancels the newest turn first, then what the turns left running.
func stopTurns(ctx context.Context, c *client.Client, turns []string) (failed error) {
	note := func(err error) {
		if err != nil && failed == nil && !client.IsConflict(err) && !client.IsNotFound(err) { // these: it has ended
			failed = err
		}
	}
	note(c.Interrupt(ctx, turns[len(turns)-1], "exit"))
	sessions, mine := map[string]bool{}, map[string]bool{}
	for queue := turns; len(queue) > 0; queue = queue[1:] {
		id := queue[0]
		mine[id] = true
		if t, err := c.GetTask(ctx, id); err != nil {
			note(err)
		} else if t.SessionID != "" {
			sessions[t.SessionID] = true
		}
		kids, err := c.ListTasks(ctx, map[string]string{"parent_task_id": id})
		note(err)
		for _, k := range kids {
			if !k.State.Terminal() {
				note(c.CancelTask(ctx, k.ID))
			}
			queue = append(queue, k.ID)
		}
	}
	for id := range sessions {
		shells, err := c.ListShells(ctx, id)
		note(err)
		for _, sh := range shells {
			if sh.State == "running" && mine[sh.TaskID] {
				note(c.KillShell(ctx, sh.ID))
			}
		}
	}
	return failed
}
