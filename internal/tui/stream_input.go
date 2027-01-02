package tui

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// runStreamInput is --input-format stream-json: every stdin line is a user
// message ({"type":"user","message":{"role":"user","content":...}}), run as
// one turn of the same session, each printed as stream-json. Every message
// gets one result, also one that cannot be sent; after a line that is no JSON
// the run ends.
func runStreamInput(ctx context.Context, opts *Options, in io.Reader) error {
	if opts.Client == nil {
		return errs.Errorf("no API client configured")
	}
	ctx, done := opts.untilUnread(ctx)
	defer done()
	watchOutput(ctx, opts)
	// Read apart: a program goes on sending while a turn runs.
	queue := newStreamQueue(ctx)
	host := newHostControl(ctx, opts, queue)
	opts.lineOut().host = host
	go queue.read(ctx, opts, host, in)
	first, failed := true, false
	var turns []string
	defer func() { endPrinted(ctx, opts, opts.SessionID, turns...) }()
	for {
		msg := queue.next()
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if msg == nil {
			break
		}
		ref, err := sendStreamed(ctx, opts, msg)
		if err == nil && ref == nil {
			host.over()
			continue // a command answered it
		}
		if err == nil {
			turns = append(turns, ref.TaskID)
			opts.NewSession = false // --session-id: the first message made it
			host.began(ref.TaskID)
			stream, stop := followStream(ctx, opts.Client, ref.TaskID)
			var sid string
			sid, err = printJSONTurn(ctx, opts, ref.TaskID, stream, first)
			stop()
			first = false
			if sid != "" {
				opts.SessionID = sid // the next message continues this session
			}
		}
		host.over()
		switch {
		case errors.Is(err, ErrPrintFailed):
			failed = true
		case err != nil:
			return err
		}
		if msg.last || errors.Is(err, errBudgetSpent) {
			break
		}
	}
	if failed {
		return ErrPrintFailed
	}
	return nil
}

// errBudgetSpent ends the run after its result is written.
var errBudgetSpent = errs.Errorf("--max-budget-usd is spent: %w", ErrPrintFailed)

// sendStreamed starts the turn of a message. Without one the message's result
// is written: ErrPrintFailed after a failure, nil after a command's answer.
func sendStreamed(ctx context.Context, opts *Options, msg *streamMessage) (*client.TaskRef, error) {
	const failure = "error_during_execution"
	if msg.err != nil {
		return nil, notSent(ctx, opts, failure, msg.err)
	}
	opts.sent = &printMessage{raw: msg.raw}
	text := msg.text
	if said, ours, err := printCommand(ctx, opts, &text); ours {
		return nil, printSaid(ctx, opts, said, err)
	}
	execution := opts.turnExecution()
	if opts.MaxCost > 0 { // for all messages together, as in Claude Code
		left := opts.MaxCost - opts.spentUSD
		if left <= 0 {
			why := errs.Errorf("%s of the %s of --max-budget-usd is spent: this message and those after it were not sent. To go on, start again with --resume %s and another budget.", Dollars(opts.spentUSD), runtime.LimitText(opts.MaxCost), opts.SessionID)
			fmt.Fprintf(errOut(opts), "onlybash: %v\n", why)
			err := notSent(ctx, opts, "error_max_budget_usd", why)
			if err == ErrPrintFailed {
				err = errBudgetSpent
			}
			return nil, err
		}
		execution.MaxBudgetUSD = min(execution.MaxBudgetUSD, left)
	}
	md := startMetadata(taskMetadata(opts), opts.SessionStart)
	undo := func() {}
	if len(msg.pictures) > 0 {
		names, remove, err := streamedPictures(ctx, opts, msg.pictures)
		if err != nil {
			return nil, notSent(ctx, opts, failure, err)
		}
		if undo = remove; md == nil {
			md = map[string]string{}
		}
		md[core.MetaPastedImages] = names
	}
	// The daemon would delete the session after this message; it goes
	// after the last one, from here.
	delete(md, "no_session_persistence")
	ref, err := submitPrinted(ctx, opts, client.TaskSubmit{
		Input: text, SessionID: opts.SessionID, Execution: &execution, Metadata: md,
	})
	if err != nil {
		undo()
		return nil, notSent(ctx, opts, failure, err)
	}
	opts.SessionStart = ""
	return ref, nil
}

// streamedPictures hands the pictures of a message to the daemon, which takes
// them from this computer's disk.
func streamedPictures(ctx context.Context, o *Options, pictures [][]byte) (names string, undo func(), err error) {
	if o.RemoteServer {
		return "", nil, errors.New("a picture reaches only the daemon of this computer, not one named with --server")
	}
	if name := o.Client.BlindModel(ctx, o.SessionID, o.AgentID); name != "" {
		return "", nil, errs.Errorf("the model %s cannot see pictures, so nothing was sent", name)
	}
	return keepPictures(pictures)
}
