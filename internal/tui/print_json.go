package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/termtext"
)

// ErrPrintFailed is returned after a JSON result with is_error has been
// written: the caller exits non-zero without printing the error again.
var ErrPrintFailed = errs.Errorf("task failed")

// printJSON writes a print-mode task as Claude Code's --output-format json
// (one result object) or stream-json (one event per line: system/init,
// assistant messages and tool uses, user tool results, then the result).
// Field names follow Claude Code's where OnlyBash has the same data.
func printJSON(ctx context.Context, opts *Options, taskID string, stream *client.EventStream) error {
	_, err := printJSONTurn(ctx, opts, taskID, stream, true)
	return err
}

// printJSONTurn prints one task; withInit sends system/init first. It returns
// the session the task ran in, so the next message can continue it.
func printJSONTurn(ctx context.Context, opts *Options, taskID string, stream *client.EventStream, withInit bool) (string, error) {
	sid, err := printJSONEvents(ctx, opts, taskID, stream, withInit)
	return sid, err
}

func printJSONEvents(ctx context.Context, opts *Options, taskID string, stream *client.EventStream, withInit bool) (sessionOut string, err error) {
	streaming := opts.OutputFormat == "stream-json"
	emit := func(v map[string]any) {
		if !streaming || ctx.Err() != nil {
			return
		}
		if v["uuid"] == nil {
			v["uuid"] = lineUUID()
		}
		if err := opts.lineOut().write(ctx, v); err != nil && opts.lineOut().stop != nil {
			opts.lineOut().stop(&lostOutput{err})
		}
	}

	var forward *forwarder
	if opts.Client != nil {
		forward = newForwarder(ctx, opts, emit)
		defer forward.close()
	}

	start := time.Now()
	sessionID := opts.SessionID
	turns := 0
	var text strings.Builder // the current assistant turn's text
	// --include-partial-messages: each turn's text also streams as
	// Anthropic-style stream_event objects.
	partialOpen := false
	streamEvent := func(event map[string]any) {
		if opts.PartialMessages {
			emit(map[string]any{"type": "stream_event", "event": event, "session_id": sessionID, "parent_tool_use_id": nil})
		}
	}
	flush := func() {
		if text.Len() == 0 {
			return
		}
		emit(messageLine(sessionID, "assistant", opts.Model, map[string]any{"type": "text", "text": text.String()}))
		text.Reset()
		if partialOpen {
			partialOpen = false
			streamEvent(map[string]any{"type": "content_block_stop", "index": 0})
			streamEvent(map[string]any{"type": "message_stop"})
		}
	}
	initSent := !withInit
	var about map[string]any // what the turn has: the daemon tells it when it starts
	defer func() { sessionOut = sessionID }()
	sendInit := func() {
		if initSent {
			return
		}
		initSent = true
		emit(initLine(opts, sessionID, about))
		if goal := opts.message().goal; goal != "" {
			emit(messageLine(sessionID, "assistant", opts.Model, map[string]any{"type": "text", "text": "Goal set: " + goal}))
		}
	}
	replayed := false
	sendReplay := func() {
		raw := opts.message().raw
		if replayed || raw == nil {
			return
		}
		replayed = true
		line := map[string]any{"session_id": sessionID, "parent_tool_use_id": nil, "isReplay": true}
		for k, v := range raw {
			line[k] = v
		}
		emit(line)
	}
	type openCall struct {
		denial
		done bool
	}
	calls := map[string]*openCall{}
	denied := []denial{}
	system := func(line map[string]any) {
		line["type"], line["session_id"] = "system", sessionID
		emit(line)
	}
	result := func(isError bool, subtype, res string, data map[string]any) error {
		flush()
		forward.close()
		num := func(k string) float64 { f, _ := data[k].(float64); return f }
		durationMS := max(0, time.Since(start).Milliseconds())
		if ms := num("elapsed_ms"); ms > 0 {
			durationMS = int64(ms)
		}
		if t := num("turn"); t > 0 { // the runtime's completion event
			turns = int(t)
		}
		if t := num("turns"); t > 0 {
			turns = int(t)
		}
		obj := resultLine(subtype, res, sessionID, data)
		usd, _ := obj["total_cost_usd"].(float64)
		opts.spentUSD += usd
		obj["num_turns"], obj["duration_ms"], obj["permission_denials"] = turns, durationMS, append(denied, forward.refused()...)
		reason, _ := data["reason"].(string)
		switch {
		case !isError:
			obj["terminal_reason"] = "completed"
			if data["deferred_tool_use"] != nil {
				obj["terminal_reason"] = "tool_deferred"
			}
		case reason == "cancelled" || ctx.Err() != nil:
			obj["terminal_reason"] = "aborted_streaming"
			for _, c := range calls {
				if !c.done {
					obj["terminal_reason"] = "aborted_tools"
				}
			}
		case reason != "":
			obj["terminal_reason"] = reason
		case about != nil:
			obj["terminal_reason"] = nil // it began, and nobody said why it ended
		}
		if isError {
			obj["errors"] = []string{res}
			if status := num("status"); status > 0 {
				obj["api_error_status"] = int(status)
			}
			if part := data["partial_output"]; part != nil {
				obj["partial_output"] = part
			}
		} else {
			for _, k := range []string{"ttft_ms", "earlier_results", "stopped_background_tasks"} {
				if v := data[k]; v != nil {
					obj[k] = v
				}
			}
		}
		if so, ok := data["structured_output"]; ok {
			obj["structured_output"] = so
		}
		if shells := RunningShells(ctx, opts, sessionID); len(shells) > 0 {
			obj["background_shells"] = shells
		}
		if err := opts.lineOut().write(ctx, obj); err != nil {
			return err
		}
		if isError {
			return ErrPrintFailed
		}
		return nil
	}

	var withheld withheldNote
	var waiting waitingNote
	var given givenAnswer
	for {
		ev, serr, done := readStream(stream)
		if done {
			var data map[string]any
			if text := given.left(ctx); text != "" {
				data = map[string]any{"partial_output": text}
			}
			if serr != nil {
				return "", result(true, "error_during_execution", serr.Error(), data)
			}
			if lost := (*lostOutput)(nil); errors.As(context.Cause(ctx), &lost) {
				return "", lost
			}
			why := "the connection to the daemon ended before the turn did. The turn may still run: onlybash agents shows it"
			if ctx.Err() != nil {
				why = "Interrupted"
			}
			return "", result(true, "error_during_execution", why, data)
		}
		if sessionID == "" && ev.SessionID != "" {
			sessionID = ev.SessionID
		}
		withheld.see(opts, ev)
		waiting.see(opts, ev)
		sayGoal(opts, ev)
		given.see(ev)
		if ev.Type == "subagent.started" {
			flush()
		}
		forward.see(ev, false)
		opts.lineOut().host.see(ev, "")
		switch ev.Type {
		case "task.started", "model.delta", "tool.start", "tool.end", "model.retry", "context.compacted", "task.completed", "task.failed", "task.cancelled":
			if a, ok := ev.Data["about"].(map[string]any); ok {
				about = a
			}
			sendInit()
			sendReplay()
		}
		switch ev.Type {
		case "model.retry":
			system(retryLine(ev.Data))
			if !streaming {
				printLimit(os.Stderr, ev)
			}
		case "context.compacted":
			flush()
			system(compactLine(ev.Data))
		case "instructions.imports":
			fmt.Fprint(termtext.Terminal(os.Stderr), ImportsLeftOut(ev.Data))
		case "prompt.files":
			sayFilesLeftOut(ev.Data)
		case "instructions.cut":
			fmt.Fprintln(termtext.Terminal(os.Stderr), "⚠ "+InstructionsCut(ev.Data))
		case "model.delta":
			if t, ok := ev.Data["turn"].(float64); ok && int(t) > turns {
				flush()
				turns = int(t)
			}
			s, _ := ShownDelta(ev)
			if s != "" && !partialOpen && opts.PartialMessages {
				partialOpen = true
				streamEvent(map[string]any{"type": "message_start", "message": map[string]any{
					"type": "message", "role": "assistant", "model": opts.Model, "content": []any{}}})
				streamEvent(map[string]any{"type": "content_block_start", "index": 0,
					"content_block": map[string]any{"type": "text", "text": ""}})
			}
			if s != "" {
				streamEvent(map[string]any{"type": "content_block_delta", "index": 0,
					"delta": map[string]any{"type": "text_delta", "text": s}})
			}
			text.WriteString(s)
		case "model.restart":
			// A broken stream was sent again: its text is streamed afresh.
			text.Reset()
		case "budget.unpriced", "budget.warning", "storage.failed", "permission.unsaved", "model.fallback":
			fmt.Fprint(termtext.Terminal(os.Stderr), RenderEvent(opts, ev))
		case "review.scope":
			if reused := ReviewReused(ev.Data); reused != "" {
				fmt.Fprintln(termtext.Terminal(os.Stderr), reused)
			}
			if cut := ReviewCut(ev.Data); cut != "" {
				fmt.Fprintln(termtext.Terminal(os.Stderr), "⚠ "+cut)
			}
		case "tool.start":
			flush()
			call, block := toolUse(ev)
			calls[call.ID] = &openCall{denial: call}
			emit(messageLine(sessionID, "assistant", opts.Model, block))
		case "goal.checked":
			if line := goalFeedback(sessionID, ev); line != nil {
				flush() // else task.completed says the answer
				emit(line)
			}
		case "hook.started", "hook.finished":
			if line := hookLine(ev); line != nil {
				sendInit()
				system(line)
			}
		case "tool.end":
			id, _ := ev.Data["tool_call_id"].(string)
			c := calls[id]
			if c == nil {
				c = &openCall{}
			}
			c.done = true
			if why, refused := ev.Data["refused"].(string); refused && c.ID != "" {
				denied = append(denied, c.denial)
				if ev.Data["refused_by_hook"] != true && opts.PermissionPromptTool == "" {
					system(deniedLine(c.denial, why))
				}
			}
			emit(messageLine(sessionID, "user", "", toolResult(ev)))
		case "task.completed":
			res, _ := ev.Data["output"].(string)
			if res == "" {
				if r, err := opts.Client.Result(ctx, taskID); err == nil {
					res = r.Output
				}
			}
			res = given.shown(res)
			if text.Len() == 0 && res != "" {
				text.WriteString(res) // the answer arrived without deltas
			}
			err := result(false, "success", res, ev.Data)
			if err == nil && opts.Suggestions && opts.Permission != core.PermPlan {
				actx, cancel := context.WithTimeout(ctx, asideWait)
				if a, aerr := opts.Client.Aside(actx, sessionID, string(runtime.AsideSuggestion)); aerr == nil && a.Text != "" {
					emit(map[string]any{"type": "prompt_suggestion", "suggestion": a.Text, "session_id": sessionID})
				}
				cancel()
			}
			return "", err
		case "task.failed":
			msg, _ := ev.Data["error"].(string)
			subtype := "error_during_execution"
			if strings.Contains(msg, "max turns reached") {
				subtype = "error_max_turns" // Claude Code's subtype for --max-turns
			} else if ev.Data["reason"] == "structured_output_retry_exhausted" {
				subtype = "error_max_structured_output_retries"
			} else if ev.Data["reason"] == "budget_exhausted" && strings.Contains(msg, "cost ") {
				subtype = "error_max_budget_usd"
			}
			return "", result(true, subtype, msg, ev.Data)
		case "task.cancelled":
			data := map[string]any{"reason": "cancelled"}
			maps.Copy(data, ev.Data)
			return "", result(true, "error_during_execution", "task cancelled", data)
		}
	}
}
