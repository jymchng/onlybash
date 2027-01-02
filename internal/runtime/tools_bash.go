package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// bashArgs is the documented argument object for the bash tool.
type bashArgs struct {
	_               [0]func()
	Command         string `json:"command"`
	TimeoutSeconds  int    `json:"timeout_seconds,omitempty"`
	Background      bool   `json:"background,omitempty"` // older name of run_in_background
	RunInBackground bool   `json:"run_in_background,omitempty"`
	Description     string `json:"description,omitempty"`
	NotifyOn        string `json:"notify_on,omitempty"`
}

func (e *EngineImpl) bashTool(cfg *Config, ws *Workspace) tool {
	def := defaultTimeout(cfg)
	t := tool{
		schema: model.ToolSchema{
			Name:        "bash",
			Description: bashDescription,
			Parameters: objectSchema(map[string]any{
				"command": stringSchema("The command to run, executed with /bin/sh -c in the workspace root."),
				"timeout_seconds": map[string]any{
					"type":        "integer",
					"description": timeoutHelp(cfg, def),
				},
				"description": stringSchema("What the command does, in 5-10 words and active voice, shown to the user while it runs (e.g. \"List files in the current folder\")."),
				"run_in_background": map[string]any{
					"type":        "boolean",
					"description": backgroundHelp(cfg),
				},
			}, "command"),
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args unsandboxedArgs
			dst := any(&args)
			if cfg.Sandbox == nil {
				dst = &args.bashArgs // the other arguments do not exist
			}
			if err := decodeArgs(raw, dst); err != nil {
				return errorResult("%v", err)
			}
			if args.Command == "" {
				return errorResult("command is required")
			}
			if cfg.Executor == nil {
				return errorResult("no shell executor is configured for this run")
			}
			timeout := def
			if args.TimeoutSeconds < 0 {
				return errorResult("timeout_seconds must not be negative")
			}
			if args.TimeoutSeconds > 0 {
				timeout = time.Duration(args.TimeoutSeconds) * time.Second
			}
			notify, err := checkNotify(cfg, args.bashArgs)
			if err != nil {
				return errorResult("%v", err)
			}
			var readOnly bool
			var refused *toolResult
			outside := args.Unsandboxed || cfg.excluded(args.Command)
			if args.Unsandboxed {
				why := cleanJustification(args.Justification)
				if why == "" {
					return errorResult("justification is required with unsandboxed: say in one sentence why the command needs to run outside the sandbox")
				}
				if n := len([]rune(why)); n > maxJustification {
					return errorResult("justification must be at most %d characters, got %d", maxJustification, n)
				}
				refused = e.permitUnsandboxed(ctx, cfg, args.Command, why)
			} else if outside {
				refused = e.permitExcluded(ctx, cfg, args.Command, ws)
			} else {
				readOnly, refused = e.permitCommand(ctx, cfg, args.Command, networkAllowed(cfg), ws)
			}
			if refused != nil {
				return *refused
			}
			req := e.commandRequest(cfg, ws, args.Command, timeout)
			req.Background = (args.Background || args.RunInBackground) && !envvar.Truthy("ONLYBASH_DISABLE_BACKGROUND_TASKS")
			req.Unsandboxed = outside // approved above
			req.ReadOnly = readOnly
			watch := cfg.watchFiles(args.Command)
			var changes func(context.Context) *snapshot.Changes
			if !req.Background {
				changes = cfg.watchChanges(ctx, args.Command, ws.Workspace)
			}
			r := e.runCommand(ctx, cfg, ws, req, args.Description, notify, limitsFor(cfg, req.Timeout, time.Duration(args.TimeoutSeconds)*time.Second))
			linkPR(ctx, cfg, ws, args.Command, &r)
			countCommand(cfg, args.Command, &r)
			if changes != nil {
				if c := changes(ctx); r.Data["background"] != true { // the person may have moved it there
					r.changes = c
				}
			}
			if watch != nil && !req.Background && ctx.Err() == nil {
				noteDiagnostics(ctx, watch, &r)
			}
			return r
		},
	}
	if cfg.Shells != nil {
		t.schema.Parameters["properties"].(map[string]any)["notify_on"] = stringSchema("With run_in_background: a regular expression; you are told when a line of output matches. The end of the command is always reported.")
	}
	if !cfg.Rules.deniesUnsandboxed() {
		addUnsandboxedSchema(t.schema.Parameters["properties"].(map[string]any), cfg.Sandbox)
	}
	return t
}

// commandRequest is how a command of this run is run.
func (e *EngineImpl) commandRequest(cfg *Config, ws *Workspace, command string, timeout time.Duration) sandbox.ExecRequest {
	if limit, ok := envvar.Millis("BASH_MAX_TIMEOUT_MS"); ok && limit > 0 && timeout > limit {
		timeout = limit // the most the model may ask for (Claude Code's variable)
	}
	maxOut := int64(e.bashOutputBudget(cfg) * 4)
	if n, ok := envvar.Int("BASH_MAX_OUTPUT_LENGTH"); ok && n > 0 && cfg.BashOutput == 0 {
		maxOut = int64(n)
	}
	req := sandbox.ExecRequest{Command: shellCommand(command), Dir: ws.Workspace, Timeout: timeout, MaxOutput: maxOut, Path: cfg.PluginBins}
	if h, ok := cfg.Hooks.(interface{ SessionEnv() string }); ok {
		req.Prelude = h.SessionEnv()
	}
	return req
}

// runCommand runs a request that was permitted.
func (e *EngineImpl) runCommand(ctx context.Context, cfg *Config, ws *Workspace, req sandbox.ExecRequest, desc string, notify *regexp.Regexp, lim shellLimits) (r toolResult) {
	if cfg.Shells != nil {
		r = e.runWatchedShell(ctx, cfg, req, desc, req.Background, notify, lim, toolOutputDir(ws))
		if r.Data != nil && notify != nil && !req.Background {
			r.Data["note"] = "notify_on was ignored: background commands are turned off here (ONLYBASH_DISABLE_BACKGROUND_TASKS)."
		}
	} else {
		res, err := cfg.Executor.Exec(ctx, req)
		if err != nil {
			if errors.Is(err, sandbox.ErrDenied) {
				return errorResult("command denied by sandbox: %v", err)
			}
			if ctx.Err() != nil {
				return interruptedResult(ctx, res, e.bashOutputBudget(cfg))
			}
			return errorResult("command could not be run: %v", err)
		}
		if res == nil {
			res = &sandbox.ExecResult{}
		}
		r = bashResult(res, e.bashOutputBudget(cfg))
	}
	noteSandbox(cfg, &r, req.Unsandboxed, req.ReadOnly)
	if !req.Unsandboxed {
		e.noteClosed(cfg, &r, req.Dir)
	}
	return r
}

// interruptedResult is a command that was stopped with its turn: what it had
// printed is kept, for the person and the model.
func interruptedResult(ctx context.Context, res *sandbox.ExecResult, maxOut int) toolResult {
	why := "command interrupted"
	if !errors.Is(ctx.Err(), context.Canceled) {
		why += ": " + ctx.Err().Error()
	}
	if res == nil {
		return errorResult("%s", why)
	}
	res.ExitCode = -1
	r := bashResult(res, maxOut)
	r.IsError, r.Data["error"] = true, why
	return r
}

//go:noinline
func bashResult(res *sandbox.ExecResult, maxOut int) toolResult {
	return bashResultAt(res, maxOut, "")
}

// bashResultAt is bashResult for a command whose complete output (stdout and
// stderr interleaved) was kept at path ("" when it was not), PRD-046: the
// truncation notes point there instead of suggesting a re-run.
func bashResultAt(res *sandbox.ExecResult, maxOut int, path string) toolResult {
	stdout, outOmitted := truncateOutputAt(res.Stdout, maxOut, "stdout", path)
	stderr, errOmitted := truncateOutputAt(res.Stderr, maxOut, "stderr", path)
	data := map[string]any{
		"exit_code":        res.ExitCode,
		"stdout":           stdout,
		"stderr":           stderr,
		"duration_ms":      res.Duration.Milliseconds(),
		"timed_out":        res.TimedOut,
		"output_truncated": outOmitted > 0 || errOmitted > 0 || res.Truncated,
	}
	if outOmitted > 0 {
		data["stdout_bytes_omitted"] = outOmitted
	}
	if errOmitted > 0 {
		data["stderr_bytes_omitted"] = errOmitted
	}
	if path != "" {
		data["output_path"] = path
	}
	if res.PID > 0 {
		data["pid"] = res.PID
		data["background"] = true
	}
	r := toolResult{Data: data, hosts: res.RefusedHosts}
	if res.TimedOut {
		r.IsError = true
	}
	return r
}

// approvalPolicy returns the effective policy: the task's execution config
// first, then the agent's, then "sensitive".
//
//go:noinline
func (e *EngineImpl) approvalPolicy(cfg *Config) string {
	if p := cfg.Execution.ApprovalPolicy; p != "" {
		return p
	}
	if cfg.Agent != nil && cfg.Agent.Execution.ApprovalPolicy != "" {
		return cfg.Agent.Execution.ApprovalPolicy
	}
	if cfg.Task != nil && cfg.Task.Execution.ApprovalPolicy != "" {
		return cfg.Task.Execution.ApprovalPolicy
	}
	return "sensitive"
}

func backgroundHelp(cfg *Config) string {
	if cfg.Shells == nil {
		return "Detach the command and return immediately with a process id instead of waiting for output."
	}
	return "Run the command in the background and return at once with a shell id. Use it for long-running work (servers, watchers, slow builds) while you do something else. You are told when it ends; read its output with shell_output and stop it with kill_shell. Do not use '&' or sleep to wait for it."
}

// runShell runs a command through the shell registry. A background shell
// returns at once; otherwise the turn waits until it ends, times out, is
// interrupted, or the user moves it to the background (ctrl+b).
// toolOutputDir is where complete command output that outgrew its tool
// result is kept (PRD-046): tool-output/ in the session's state folder,
// beside memory/ and artifact/.
func toolOutputDir(ws *Workspace) string {
	if ws == nil || ws.Memory == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(ws.Memory), "tool-output")
}

func (e *EngineImpl) runShell(ctx context.Context, cfg *Config, req sandbox.ExecRequest, desc string, background bool, timeout time.Duration, spillDir string) toolResult {
	return e.runWatchedShell(ctx, cfg, req, desc, background, nil, shellLimits{foreground: timeout}, spillDir)
}

// runWatchedShell is runShell for a command whose matching lines the agent
// hears of (notify_on; nil for none).
func (e *EngineImpl) runWatchedShell(ctx context.Context, cfg *Config, req sandbox.ExecRequest, desc string, background bool, notify *regexp.Regexp, lim shellLimits, spillDir string) toolResult {
	sessionID, taskID := "", ""
	if cfg.Session != nil {
		sessionID = cfg.Session.ID
	}
	if cfg.Task != nil {
		taskID = cfg.Task.ID
	}
	if ctx.Err() != nil {
		return interruptedResult(ctx, nil, 0)
	}
	req.Timeout = 0 // the limit is kept here: a command that moves to the background goes on after it
	sh := cfg.Shells.startWatched(sessionID, taskID, toolCallIDFrom(ctx), desc, cfg.Executor, req, background, notify, spillDir, e.bashOutputBudget(cfg))
	if background {
		if ctx.Err() != nil {
			// Stopped as it started: who stopped the turn may have looked for
			// its background commands before this one was there to be seen.
			cfg.Shells.markNotified(sh.info.ID)
			cfg.Shells.Kill(sh.info.ID)
			return interruptedResult(ctx, sh.result, e.bashOutputBudget(cfg))
		}
		cfg.Shells.limit(sh, lim.started)
		if lim.awaited && notify == nil { // a watch may never end
			cfg.Shells.awaitStarted(sh)
		}
		return toolResult{Data: map[string]any{
			"shell_id":   sh.info.ID,
			"background": true,
			"message":    fmt.Sprintf("Command running in background with ID: %s. You will be told when it ends, so do not poll it; carry on, or end your turn. Read its output with shell_output.", sh.info.ID),
		}}
	}
	defer cfg.Shells.forget(sh)
	first := lim.foreground
	if lim.early > 0 {
		first = min(first, lim.early)
	}
	timer := time.NewTimer(first)
	defer timer.Stop()
	// While the turn waits, the newest lines go to clients as tool.output
	// at most every liveOutputEvery, and what was not sent by then when the
	// command ends; only when there is something new to see (PRD-048).
	tick := time.NewTicker(liveOutputEvery)
	defer tick.Stop()
	var sent int64
	var sentTail string
	sendTail := func() {
		total := sh.log.Total()
		if total == sent {
			return
		}
		data, _, _ := sh.log.ReadFrom(max(0, total-liveTailBytes), 0)
		tail := liveTail(string(data))
		sent = total
		if tail == sentTail || strings.TrimSpace(tail) == "" {
			return
		}
		sentTail = tail
		e.emit(cfg, "tool.output", map[string]any{
			"tool_call_id": toolCallIDFrom(ctx),
			"shell_id":     sh.info.ID,
			"tail":         tail,
			"total_bytes":  total,
		})
	}
wait:
	for {
		select {
		case <-sh.done:
			sendTail()
			break wait
		case <-tick.C:
			sendTail()
		case <-sh.promoted:
			return toolResult{Data: map[string]any{
				"shell_id":   sh.info.ID,
				"background": true,
				"message":    fmt.Sprintf("Command was manually backgrounded by user with ID: %s. You will be told when it ends, so do not poll it; carry on, or end your turn. Read its output with shell_output.", sh.info.ID),
			}}
		case <-timer.C:
			if lim.moves && ctx.Err() == nil {
				if !cfg.Shells.overtime(sh, lim.moved) {
					continue // it ended, or the person moved it, just now
				}
				sendTail()
				return overtimeResult(sh, first, first < lim.foreground, e.bashOutputBudget(cfg))
			}
			cfg.Shells.Kill(sh.info.ID)
			sendTail()
			res := sh.result
			if res == nil {
				res = &sandbox.ExecResult{}
			}
			res.TimedOut, res.ExitCode = true, -1
			return bashResult(res, e.bashOutputBudget(cfg))
		case <-ctx.Done():
			cfg.Shells.Kill(sh.info.ID)
			sendTail()
			return interruptedResult(ctx, sh.result, e.bashOutputBudget(cfg))
		}
	}
	if sh.err != nil {
		if errors.Is(sh.err, sandbox.ErrDenied) {
			return errorResult("command denied by sandbox: %v", sh.err)
		}
		return errorResult("command could not be run: %v", sh.err)
	}
	res := sh.result
	if res == nil {
		res = &sandbox.ExecResult{}
	}
	cfg.Shells.mu.Lock()
	path := sh.info.OutputPath
	cfg.Shells.mu.Unlock()
	return bashResultAt(res, e.bashOutputBudget(cfg), path)
}

type shellArgs struct {
	ShellID string `json:"shell_id"`
	// Block waits for the shell to end (shell_output), up to Timeout.
	Block bool `json:"block,omitempty"`
	// Offset reads on from there; a notify_on notice names one (PRD-065).
	Offset         *int64 `json:"offset,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

func (e *EngineImpl) shellOutputTool(cfg *Config) tool {
	return tool{
		schema: model.ToolSchema{
			Name:        "shell_output",
			Description: "Read a background shell's state and output (stdout and stderr interleaved, newest last). You are told when a background shell ends, so never call this in a loop to wait: to wait, set block (the call returns when the shell ends or the timeout passes).",
			Parameters: objectSchema(map[string]any{
				"shell_id":        stringSchema("The id run_in_background returned."),
				"block":           typeSchema("boolean", "Wait for the shell to end before returning."),
				"timeout_seconds": typeSchema("integer", "With block: the longest wait, 1-600 seconds (default 30)."),
			}, "shell_id"),
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args shellArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			info, ok := cfg.Shells.Get(args.ShellID)
			if !ok || (cfg.Session != nil && info.SessionID != cfg.Session.ID) {
				return errorResult("no shell %q in this session", args.ShellID)
			}
			if args.Block && info.State == ShellRunning {
				wait := 30 * time.Second
				if args.TimeoutSeconds > 0 {
					wait = time.Duration(min(args.TimeoutSeconds, 600)) * time.Second
				}
				cfg.Shells.wait(ctx, args.ShellID, wait)
				info, _ = cfg.Shells.Get(args.ShellID)
			}
			if info.State != ShellRunning {
				// Read here: no separate "ended" notice later.
				cfg.Shells.markNotified(info.ID)
			}
			var next *int64
			if args.Offset != nil {
				if at, ok := cfg.Shells.ReadOutput(info.ID, max(0, *args.Offset), 16<<10); ok {
					info.Output, info.Truncated, next = at.Output, at.Gap, at.NextOffset
				}
			}
			out, omitted := truncateOutput(tailBytes(info.Output, 64<<10), 16<<10, "output")
			data := map[string]any{"shell_id": info.ID, "state": info.State, "command": info.Command, "output": out}
			if next != nil {
				data["next_offset"] = *next
			}
			if info.ExitCode != nil {
				data["exit_code"] = *info.ExitCode
			}
			if omitted > 0 || info.Truncated {
				data["output_truncated"] = true
			}
			if info.Monitor != "" {
				data["note"] = "The output is " + monitorNote + ". Plugin: " + info.Monitor
			}
			r := toolResult{Data: data}
			if info.Own {
				data["note"] = ownNote
				return r
			}
			noteSandbox(cfg, &r, info.Unsandboxed, info.ReadOnly)
			if !info.Unsandboxed {
				e.noteClosed(cfg, &r, cfg.Workspace)
			}
			return r
		},
	}
}

func killShellTool(cfg *Config) tool {
	return tool{
		schema: model.ToolSchema{
			Name:        "kill_shell",
			Description: "Stop a running background shell by its id. Use it for servers or watchers you no longer need; a shell that already ended is left as it is. It also stops a running subagent that you started, with what that one started.",
			Parameters:  objectSchema(map[string]any{"shell_id": stringSchema("The id run_in_background returned, or a subagent's name, description or id.")}, "shell_id"),
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args shellArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			info, ok := cfg.Shells.Get(args.ShellID)
			if !ok || (cfg.Session != nil && info.SessionID != cfg.Session.ID) {
				if cfg.StopAgent == nil {
					return errorResult("no shell %q in this session", args.ShellID)
				}
				name, err := cfg.StopAgent(ctx, strings.TrimSpace(args.ShellID))
				if err != nil {
					return errorResult("no shell %q in this session, and %v", args.ShellID, err)
				}
				return toolResult{Data: map[string]any{"message": "Stopped the subagent " + name + "."}}
			}
			info, killed := cfg.Shells.Kill(args.ShellID)
			if !killed {
				return toolResult{Data: map[string]any{"shell_id": info.ID, "state": info.State, "message": "Shell had already ended."}}
			}
			// The agent stopped it: no "stopped" notice later.
			cfg.Shells.markNotified(info.ID)
			return toolResult{Data: map[string]any{"shell_id": info.ID, "state": info.State, "message": "Successfully killed shell " + info.ID + "."}}
		},
	}
}

func tailBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// shellCommand applies ONLYBASH_ENV_FILE (Claude Code's CLAUDE_ENV_FILE: a
// script sourced before each command) and ONLYBASH_SHELL_PREFIX (Claude
// Code's CLAUDE_CODE_SHELL_PREFIX: a wrapper that receives the command, for
// auditing or logging).
func shellCommand(cmd string) string {
	if f := envvar.Get("ONLYBASH_ENV_FILE"); f != "" {
		cmd = ". " + shellQuote(f) + "; " + cmd
	}
	if p := envvar.Get("ONLYBASH_SHELL_PREFIX"); p != "" {
		cmd = p + " " + shellQuote(cmd)
	}
	return cmd
}

//go:noinline
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Live output (PRD-048).
const (
	liveOutputEvery = 250 * time.Millisecond
	liveTailBytes   = 2048
	liveTailLines   = 8
	liveLineRunes   = 240
)

var ansiEscape = lazyregexp.New(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[@-Z\\-_]`)

// liveTail is the last few lines of output as a person would see them:
// escape sequences removed, carriage-return progress lines collapsed to
// their final state, at most liveTailLines lines of liveLineRunes runes.
func liveTail(s string) string {
	s = ansiEscape.ReplaceAllString(s, "")
	s = strings.TrimRight(s, "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > liveTailLines+1 {
		lines = lines[len(lines)-liveTailLines-1:]
	}
	out := make([]string, 0, len(lines))
	for i, l := range lines {
		if i == 0 && len(lines) > liveTailLines {
			continue // likely cut mid-line by the byte window
		}
		l = strings.TrimRight(l, "\r")
		if j := strings.LastIndexByte(l, '\r'); j >= 0 {
			l = l[j+1:]
		}
		if r := []rune(l); len(r) > liveLineRunes {
			l = string(r[:liveLineRunes]) + "…"
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
