package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// TurnTool is a tool offered for one run only, implemented by the caller
// (the server's workflow driver, PRD-018). Built-in tools keep their names:
// a turn tool with a built-in's name is not offered. Deny rules and --tools
// never remove a turn tool, since the driver offered it on purpose and a
// phase without its transition tool could not finish. A turn tool call does
// not pass the permission gate: it changes only state the driver owns, as
// todo_write does. A command it runs through its CommandRunner does pass it.
type TurnTool struct {
	Schema model.ToolSchema
	// Call runs the tool; data becomes the result object for the model.
	Call func(ctx context.Context, args json.RawMessage) (data map[string]any, isError bool)
	// CallExec, when set, is used instead of Call, with a runner for a shell
	// command (a goal's check, PRD-064).
	CallExec func(ctx context.Context, args json.RawMessage, run CommandRunner) (data map[string]any, isError bool)
	// EndsTurn: when Call succeeds the run completes after this tool round,
	// as finish does; later calls in the round are not run, and each gets a
	// result saying so. The run's output is data["message"].
	EndsTurn bool
	// EndsTurnIf decides per call instead of EndsTurn, from the result data.
	EndsTurnIf func(data map[string]any) bool
	// Pinned tools are listed first, as finish and structured_output are.
	Pinned bool
}

// ends reports whether a successful call with result data ends the turn.
func (t *TurnTool) ends(data map[string]any) bool {
	if t.EndsTurnIf != nil {
		return t.EndsTurnIf(data)
	}
	return t.EndsTurn
}

// turnTool is cfg's turn tool called name, if any.
func turnTool(cfg *Config, name string) *TurnTool {
	for i := range cfg.TurnTools {
		if cfg.TurnTools[i].Schema.Name == name {
			return &cfg.TurnTools[i]
		}
	}
	return nil
}

// registerTurnTools adds cfg's turn tools after every filter, pinned ones
// first in the order given.
func (e *EngineImpl) registerTurnTools(r *toolRegistry, cfg *Config, ws *Workspace, builtin map[string]bool) {
	var pinned []string
	for i := range cfg.TurnTools {
		tt := cfg.TurnTools[i]
		name := tt.Schema.Name
		if name == "" || builtin[name] || r.has(name) {
			continue
		}
		r.register(tool{schema: tt.Schema, exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var data map[string]any
			var isErr bool
			switch {
			case tt.CallExec != nil:
				data, isErr = tt.CallExec(ctx, raw, e.commandRunner(cfg, ws))
			case tt.Call != nil:
				data, isErr = tt.Call(ctx, raw)
			default:
				return errorResult("%s is not available", name)
			}
			if data == nil {
				data = map[string]any{}
			}
			return toolResult{Data: data, IsError: isErr}
		}})
		if tt.Pinned {
			pinned = append(pinned, name)
		}
	}
	for i := len(pinned) - 1; i >= 0; i-- {
		r.pin(pinned[i])
	}
}

// notRunResult is the result of a call after a turn-ending tool in the
// same round.
func notRunResult(endedBy string) string {
	return toolResult{Data: map[string]any{
		"error": fmt.Sprintf("not run: %s ended the turn before this call", endedBy),
	}, IsError: true}.encode()
}

// CommandResult is what a CommandRunner's command did.
type CommandResult struct {
	ExitCode int
	// Output is the end of stdout and stderr, interleaved, as plain text.
	Output   string
	Duration time.Duration
	// NotRun, when set, is why there is no exit code to go by: refused by
	// the permissions, timed out, stopped, or not started.
	NotRun string
}

// CommandRunner runs one shell command in the project folder with exactly
// the power of a bash call: the same rules, permission mode, prompts and
// sandbox. timeout does not include the wait for a person's permission.
type CommandRunner func(ctx context.Context, command string, timeout time.Duration) CommandResult

func (e *EngineImpl) commandRunner(cfg *Config, ws *Workspace) CommandRunner {
	return func(ctx context.Context, command string, timeout time.Duration) CommandResult {
		if cfg.Executor == nil {
			return CommandResult{NotRun: "no shell executor is configured for this run"}
		}
		if limit, ok := envvar.Millis("BASH_MAX_TIMEOUT_MS"); ok && limit > 0 && timeout > limit {
			timeout = limit
		}
		// The hooks judge this command, not the turn tool that runs it: the
		// decision they made about that call is replaced in ctx.
		parent, _ := ctx.Value(hookedCallKey{}).(hookedCall)
		args, _ := json.Marshal(map[string]string{"command": command})
		call := model.ToolCall{ID: parent.id, Name: "bash", Arguments: string(args)}
		ctx, refused, _ := e.preToolUse(ctx, cfg, &runState{ws: ws}, &call)
		if refused != nil {
			why, _ := refused.Data["error"].(string)
			return CommandResult{NotRun: why}
		}
		var hooked struct {
			Command string `json:"command"`
		}
		if json.Unmarshal([]byte(call.Arguments), &hooked) != nil || hooked.Command != command {
			// Another command's exit code would say nothing about this one.
			return CommandResult{NotRun: "a PreToolUse hook changed the command"}
		}
		networkAllowed := cfg.Agent == nil || cfg.Agent.Sandbox.Network
		var readOnly bool
		var r *toolResult
		if effectiveMode(cfg) == core.PermPlan {
			// Not in a read-only sandbox instead: a check that could not
			// write its build cache would count as failed.
			r = e.permit(ctx, cfg, permExec, "bash", command, commandSensitive(cfg, command, networkAllowed, ws.Workspace))
		} else {
			readOnly, r = e.permitCommand(ctx, cfg, command, networkAllowed, ws)
		}
		if r != nil {
			why, _ := r.Data["error"].(string)
			if why == "" {
				why = "permission was refused"
			}
			return CommandResult{NotRun: why}
		}
		tail := &tailWriter{max: commandTailBytes}
		res, err := cfg.Executor.Exec(ctx, sandbox.ExecRequest{Command: shellCommand(command), Dir: ws.Workspace, Timeout: timeout, Output: tail, ReadOnly: readOnly})
		out := CommandResult{Output: tail.String()}
		if res != nil {
			out.ExitCode, out.Duration = res.ExitCode, res.Duration
			if out.Output == "" { // an executor without live output
				out.Output = tailBytes(res.Stdout+res.Stderr, commandTailBytes)
			}
		}
		out.Output = plainText(out.Output)
		switch {
		case ctx.Err() != nil:
			out.NotRun = fmt.Sprintf("stopped: %v", ctx.Err())
		case errors.Is(err, sandbox.ErrDenied):
			out.NotRun = fmt.Sprintf("denied by the sandbox: %v", err)
		case err != nil:
			out.NotRun = fmt.Sprintf("the command could not be run: %v", err)
		case res == nil:
			out.NotRun = "the executor gave no result"
		case res.TimedOut:
			out.NotRun = fmt.Sprintf("timed out after %s", timeout)
		}
		return out
	}
}

const commandTailBytes = 16 << 10

// tailWriter keeps the last max bytes written; stdout and stderr write it
// at the same time.
type tailWriter struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(p)
	if len(p) > t.max {
		p = p[len(p)-t.max:]
	}
	if drop := len(t.buf) + len(p) - t.max; drop > 0 {
		t.buf = t.buf[:copy(t.buf, t.buf[drop:])]
	}
	t.buf = append(t.buf, p...)
	return n, nil
}

func (t *tailWriter) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// plainText removes escape sequences and control characters: the text is
// shown again in terminals.
func plainText(s string) string {
	s = strings.ReplaceAll(ansiEscape.ReplaceAllString(s, ""), "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\r':
			return '\n'
		case unicode.IsControl(r) && r != '\n' && r != '\t':
			return -1
		}
		return r
	}, s)
}

// goalCheckChange matches a command that would change a goal's check
// through the CLI or the API. Checks are the person's to change, so such a
// command counts as sensitive. It is a guard against the obvious route, not
// a boundary: a shell that may reach the API can reach all of it.
var goalCheckChange = lazyregexp.New(`(?i)goal-(max|flow)["']?\s+["']?check\b|/goals/[^\s/]+/check\b`)
