package tui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// runStreamInput is --input-format stream-json: every stdin line is a user
// message ({"type":"user","message":{"role":"user","content":...}}), run as
// one turn of the same session, each printed as stream-json.
func runStreamInput(ctx context.Context, opts *Options, in io.Reader) error {
	if opts.Client == nil {
		return errs.Errorf("no API client configured")
	}
	ctx, opts.outputLost = context.WithCancelCause(ctx)
	defer opts.outputLost(nil)
	// Read apart, so ctrl+c ends the wait for the next message.
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	lines := make(chan string)
	go func() {
		defer close(lines)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	first, failed := true, false
	var turns []string
	defer func() { endPrinted(ctx, opts, opts.SessionID, turns...) }()
	for {
		var line string
		more := false
		select {
		case <-ctx.Done():
		case line, more = <-lines:
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if !more {
			break
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		text, err := userMessageText(line)
		if err != nil {
			return err
		}
		opts.replay = nil
		if opts.ReplayUserMessages && text != "" {
			var raw map[string]any
			if json.Unmarshal([]byte(line), &raw) == nil {
				opts.replay = raw
			}
		}
		if text == "" {
			continue
		}
		if said, ours, err := printCommand(ctx, opts, &text); ours {
			if err = printSaid(opts, said, err); errors.Is(err, ErrPrintFailed) {
				failed = true
			} else if err != nil {
				return err
			}
			continue
		}
		execution := opts.turnExecution()
		if opts.MaxCost > 0 { // for all messages together, as in Claude Code
			left := opts.MaxCost - opts.spentUSD
			if left <= 0 {
				fmt.Fprintf(errOut(opts), "onlybash: %s of the %s of --max-budget-usd is spent: this message and those after it were not sent. To go on, start again with --resume %s and another budget.\n", Dollars(opts.spentUSD), runtime.LimitText(opts.MaxCost), opts.SessionID)
				return ErrPrintFailed
			}
			execution.MaxBudgetUSD = min(execution.MaxBudgetUSD, left)
		}
		md := startMetadata(taskMetadata(opts), opts.SessionStart)
		opts.SessionStart = ""
		// The daemon would delete the session after this message; it goes
		// after the last one, from here.
		delete(md, "no_session_persistence")
		ref, err := submitPrinted(ctx, opts, client.TaskSubmit{
			Input: text, SessionID: opts.SessionID, Execution: &execution, Metadata: md,
		})
		if err != nil {
			return err
		}
		turns = append(turns, ref.TaskID)
		opts.NewSession = false // --session-id: the first message made it
		stream, stop := followStream(ctx, opts.Client, ref.TaskID)
		sid, perr := printJSONTurn(ctx, opts, ref.TaskID, stream, first)
		stop()
		first = false
		if sid != "" {
			opts.SessionID = sid // the next message continues this session
		}
		if errors.Is(perr, ErrPrintFailed) {
			failed = true
			continue
		}
		if perr != nil {
			return perr
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if failed {
		return ErrPrintFailed
	}
	return nil
}

// userMessageText reads a stream-json user line: content is a string or a
// list of parts whose text parts are joined.
func userMessageText(line string) (string, error) {
	var msg struct {
		Type    string `json:"type"`
		Message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		return "", errs.Errorf("stream-json input: %v", err)
	}
	if msg.Type != "user" {
		return "", nil // other kinds (control messages) are not turns
	}
	var s string
	if json.Unmarshal(msg.Message.Content, &s) == nil {
		return strings.TrimSpace(s), nil
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(msg.Message.Content, &parts); err != nil {
		return "", errs.Errorf("stream-json input: content must be a string or a list of parts")
	}
	var b textBuilder
	for _, p := range parts {
		if p.Type == "text" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(p.Text)
		}
	}
	return strings.TrimSpace(b.String()), nil
}
