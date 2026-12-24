package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/termtext"
)

// ErrPrintFailed is returned after a JSON result with is_error has been
// written: the caller exits non-zero without printing the error again.
var ErrPrintFailed = errs.Errorf("task failed")

// printJSON writes a print-mode task as Claude Code's --output-format json
// (one result object) or stream-json (one event per line: system/init,
// assistant messages and tool uses, user tool results, then the result).
// Field names follow Claude Code's where OnlyBash has the same data.
func printJSON(ctx context.Context, opts Options, taskID string, stream *client.EventStream) error {
	_, err := printJSONTurn(ctx, opts, taskID, stream, true)
	return err
}

// printJSONTurn prints one task; withInit sends system/init first. It returns
// the session the task ran in, so the next message can continue it.
func printJSONTurn(ctx context.Context, opts Options, taskID string, stream *client.EventStream, withInit bool) (string, error) {
	sid, err := printJSONEvents(ctx, opts, taskID, stream, withInit)
	return sid, err
}

func printJSONEvents(ctx context.Context, opts Options, taskID string, stream *client.EventStream, withInit bool) (sessionOut string, err error) {
	out := termtext.Terminal(opts.Out)
	streaming := opts.OutputFormat == "stream-json"
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	emit := func(v map[string]any) {
		if !streaming || ctx.Err() != nil {
			return
		}
		if err := enc.Encode(v); err != nil && opts.outputLost != nil {
			opts.outputLost(&lostOutput{err})
		}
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
		emit(map[string]any{"type": "assistant", "session_id": sessionID, "parent_tool_use_id": nil,
			"message": map[string]any{"role": "assistant", "type": "message", "model": opts.Model,
				"content": []any{map[string]any{"type": "text", "text": text.String()}}}})
		text.Reset()
		if partialOpen {
			partialOpen = false
			streamEvent(map[string]any{"type": "content_block_stop", "index": 0})
			streamEvent(map[string]any{"type": "message_stop"})
		}
	}
	initSent := !withInit
	defer func() { sessionOut = sessionID }()
	sendInit := func() {
		if initSent {
			return
		}
		initSent = true
		emit(map[string]any{"type": "system", "subtype": "init", "session_id": sessionID,
			"cwd": opts.Workspace, "model": opts.Model, "permissionMode": string(opts.Permission)})
	}
	replayed := false
	sendReplay := func() {
		if replayed || opts.replay == nil {
			return
		}
		replayed = true
		line := map[string]any{"session_id": sessionID, "parent_tool_use_id": nil, "isReplay": true}
		for k, v := range opts.replay {
			line[k] = v
		}
		emit(line)
	}
	result := func(isError bool, subtype, res string, data map[string]any) error {
		flush()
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
		obj := map[string]any{
			"type": "result", "subtype": subtype, "is_error": isError,
			"result": res, "session_id": sessionID, "num_turns": turns,
			"duration_ms": durationMS, "total_cost_usd": num("cost_usd"),
			"usage": map[string]any{
				"input_tokens":  int64(num("input_tokens")),
				"output_tokens": int64(num("output_tokens")),
			},
			"stop_reason": "end_turn", "terminal_reason": "completed",
		}
		if so, ok := data["structured_output"]; ok {
			obj["structured_output"] = so
		}
		if shells := RunningShells(ctx, opts, sessionID); len(shells) > 0 {
			obj["background_shells"] = shells
		}
		if isError {
			obj["stop_reason"], obj["terminal_reason"] = nil, subtype
		}
		if err := enc.Encode(obj); err != nil {
			return err
		}
		if isError {
			return ErrPrintFailed
		}
		return nil
	}

	var withheld withheldNote
	for {
		ev, serr, done := readStream(stream)
		if done {
			if serr != nil {
				return "", result(true, "error_during_execution", serr.Error(), nil)
			}
			if lost := (*lostOutput)(nil); errors.As(context.Cause(ctx), &lost) {
				return "", lost
			}
			why := "task stream closed before completion"
			if ctx.Err() != nil {
				why = "Interrupted"
			}
			return "", result(true, "error_during_execution", why, nil)
		}
		if sessionID == "" && ev.SessionID != "" {
			sessionID = ev.SessionID
		}
		withheld.see(&opts, ev)
		sendInit()
		sendReplay()
		switch ev.Type {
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
			s, _ := ev.Data["text"].(string)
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
		case "budget.unpriced", "budget.warning", "storage.failed", "model.fallback":
			fmt.Fprint(termtext.Terminal(os.Stderr), RenderEvent(&opts, ev))
		case "review.scope":
			if cut := ReviewCut(ev.Data); cut != "" {
				fmt.Fprintln(termtext.Terminal(os.Stderr), "⚠ "+cut)
			}
		case "tool.start":
			flush()
			id, _ := ev.Data["tool_call_id"].(string)
			name, _ := ev.Data["tool"].(string)
			var input any = map[string]any{}
			if raw, _ := ev.Data["arguments"].(string); raw != "" {
				_ = json.Unmarshal([]byte(raw), &input)
			}
			emit(map[string]any{"type": "assistant", "session_id": sessionID, "parent_tool_use_id": nil,
				"message": map[string]any{"role": "assistant", "type": "message", "model": opts.Model,
					"content": []any{map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}}}})
		case "tool.end":
			id, _ := ev.Data["tool_call_id"].(string)
			isErr, _ := ev.Data["is_error"].(bool)
			content, _ := ev.Data["summary"].(string)
			if p, _ := ev.Data["output"].(string); p != "" {
				content = p
			}
			emit(map[string]any{"type": "user", "session_id": sessionID, "parent_tool_use_id": nil,
				"message": map[string]any{"role": "user",
					"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": content, "is_error": isErr}}}})
		case "task.completed":
			res, _ := ev.Data["output"].(string)
			if res == "" {
				if r, err := opts.Client.Result(ctx, taskID); err == nil {
					res = r.Output
				}
			}
			if text.Len() == 0 && res != "" {
				text.WriteString(res) // the answer arrived without deltas
			}
			return "", result(false, "success", res, ev.Data)
		case "task.failed":
			msg, _ := ev.Data["error"].(string)
			subtype := "error_during_execution"
			if strings.Contains(msg, "max turns reached") {
				subtype = "error_max_turns" // Claude Code's subtype for --max-turns
			}
			return "", result(true, subtype, msg, ev.Data)
		case "task.cancelled":
			return "", result(true, "error_during_execution", "task cancelled", ev.Data)
		}
	}
}
