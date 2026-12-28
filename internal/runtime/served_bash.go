package runtime

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
)

// The bash tool for another program (`onlybash mcp serve`): the rules, the
// hooks, the check for dangerous removals and the sandbox are those of a run,
// and nobody is asked here.

const servedDescription = `Run a shell command in the project's folder and return its exit code, output and duration.
- Each call runs in a fresh /bin/sh -c in that folder: a cd or variable does not carry to the next call.
- Commands get no input and cannot stay in the background.
- The settings of OnlyBash for the folder can refuse a command. The answer then says why.`

// ServedBash is that tool's schema.
func ServedBash() model.ToolSchema {
	return model.ToolSchema{Name: "bash", Description: servedDescription, Parameters: objectSchema(map[string]any{
		"command":         stringSchema("The command to run."),
		"timeout_seconds": map[string]any{"type": "integer", "description": "Optional limit in seconds; the command is stopped when it passes."},
	}, "command")}
}

type servedArgs struct {
	Command        string `json:"command"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

func readServedArgs(raw json.RawMessage) (args servedArgs, problem *toolResult) {
	r := errorResult("command is required")
	if err := decodeArgs(raw, &args); err != nil {
		r = errorResult("%v", err)
	} else if args.TimeoutSeconds < 0 {
		r = errorResult("timeout_seconds must not be negative")
	} else if args.Command != "" {
		return args, nil
	}
	return args, &r
}

// RunServed runs one call of ServedBash as cfg says and returns the result as
// JSON. The rules and hooks for a call are those of runToolCall.
func (e *EngineImpl) RunServed(ctx context.Context, cfg *Config, raw json.RawMessage) (text string, isError bool) {
	st := &runState{ws: &Workspace{Workspace: cfg.Workspace}}
	call := model.ToolCall{ID: core.NewID("call_"), Name: "bash", Arguments: string(raw)}
	var notes []string
	args, refused := readServedArgs(raw)
	if refused == nil {
		ctx, refused, notes = e.preToolUse(ctx, cfg, st, &call)
	}
	readOnly := false
	for first := true; refused == nil; first = false {
		args, refused = readServedArgs(json.RawMessage(call.Arguments)) // a hook can change them
		if refused == nil {
			ctx, refused = e.permitCall(ctx, cfg, call)
		}
		if refused == nil {
			readOnly, refused = e.permitCommand(ctx, cfg, args.Command, networkAllowed(cfg), st.ws)
		}
		if refused == nil || refused.redo == nil || !first {
			break
		}
		ctx, refused = e.redone(ctx, cfg, &call, refused.redo), nil
	}
	if hc, _ := ctx.Value(hookedCallKey{}).(hookedCall); refused == nil && hc.decision == hooks.Ask {
		// In a conversation bypass mode passes over it; here it counts always.
		r := errorResult("A PreToolUse hook asks the user first, and nobody can be asked here. The command was not run.")
		refused = &r
	}
	if refused != nil {
		return withHookNotes(servedText(refused), notes), true
	}
	timeout := defaultTimeout(cfg)
	if args.TimeoutSeconds > 0 {
		timeout = time.Duration(args.TimeoutSeconds) * time.Second
	}
	req := e.commandRequest(cfg, st.ws, args.Command, timeout)
	req.ReadOnly = readOnly
	watch := e.stopwatch(cfg)
	r := e.runCommand(ctx, cfg, st.ws, req, "", nil, shellLimits{foreground: timeout})
	payload := servedText(&r)
	more, output := e.postToolUse(ctx, cfg, st, call, &r, watch().Milliseconds())
	if output != nil {
		payload = replacedOutput(output)
	}
	return withHookNotes(payload, append(notes, more...)), r.IsError
}

func servedText(r *toolResult) string {
	b, err := json.Marshal(r.Data)
	if err != nil {
		return "{}"
	}
	return string(b)
}
