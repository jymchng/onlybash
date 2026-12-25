package runtime

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// The bash tool for another program (`onlybash mcp serve`): the rules, the
// check for dangerous removals and the sandbox are those of a run, and nobody
// is asked here.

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

// RunServed runs one call of ServedBash as cfg says and returns the result as
// JSON.
func (e *EngineImpl) RunServed(ctx context.Context, cfg *Config, raw json.RawMessage) (text string, isError bool) {
	var args struct {
		Command        string `json:"command"`
		TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	}
	r := errorResult("command is required")
	if err := decodeArgs(raw, &args); err != nil {
		r = errorResult("%v", err)
	} else if args.TimeoutSeconds < 0 {
		r = errorResult("timeout_seconds must not be negative")
	} else if args.Command != "" {
		timeout := defaultTimeout(cfg)
		if args.TimeoutSeconds > 0 {
			timeout = time.Duration(args.TimeoutSeconds) * time.Second
		}
		ws := &Workspace{Workspace: cfg.Workspace}
		readOnly, refused := e.permitCommand(ctx, cfg, args.Command, networkAllowed(cfg), ws)
		if refused != nil {
			r = *refused
		} else {
			req := e.commandRequest(cfg, ws, args.Command, timeout)
			req.ReadOnly = readOnly
			r = e.runCommand(ctx, cfg, ws, req, "", nil, shellLimits{foreground: timeout})
		}
	}
	b, err := json.Marshal(r.Data)
	if err != nil {
		return err.Error(), true
	}
	return string(b), r.IsError
}
