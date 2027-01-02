package runtime

import (
	"context"
	"errors"
	"time"

	"github.com/jymchng/onlybash/internal/ownshell"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// A "!" command that the person moved to the background (ctrl+b): it runs
// already, in a process that the terminal started, and the registry only
// follows it. Nothing here starts a command.

// ownNote tells the model whose command it is.
const ownNote = "The person started this command with !, with their own permissions and outside your sandbox. Yours are not changed by it."

// ownCommand is the "executor" of such a command.
type ownCommand struct {
	sandbox.Executor // Shells only calls Exec

	run *ownshell.Run
}

func (o *ownCommand) shellID() string { return OwnShellID(o.run.ID) }

// OwnShellID is the shell of the "!" command id.
func OwnShellID(id string) string { return "sh_" + id }

func (o *ownCommand) Exec(ctx context.Context, req sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	defer o.run.Close()
	ended := make(chan struct{})
	defer close(ended)
	limit := time.NewTimer(req.Timeout)
	defer limit.Stop()
	late := make(chan bool, 1)
	go func() {
		select {
		case <-ended:
			return
		case <-limit.C:
			late <- true
		case <-ctx.Done():
		}
		o.run.Stop()
	}()
	end, err := o.run.Follow(context.Background(), req.Output, req.Output)
	if err != nil {
		return nil, err
	}
	if end.Error != "" {
		return nil, errors.New(end.Error)
	}
	res := &sandbox.ExecResult{ExitCode: end.Code}
	select {
	case <-late:
		res.TimedOut = true
	default:
	}
	if end.Stopped {
		res.ExitCode = -1
	}
	return res, nil
}

// TakeOwn follows the "!" command run from now on as a background shell of the
// session. The one that took it before answers a second request.
func (r *Shells) TakeOwn(sessionID string, run *ownshell.Run) ShellInfo {
	sh := r.start(sessionID, "", "", "", &ownCommand{run: run}, sandbox.ExecRequest{Command: run.Command}, true, "", 0)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshot(sh, false)
}
