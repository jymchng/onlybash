package runtime

// Parallel read-only tool calls (PRD-047). Several calls in one model turn
// that cannot change anything and need nobody's approval — reading files,
// fetching pages, searching, read-only shell commands — run side by side;
// everything else keeps strict call order. A call that is not safe is a
// barrier: it waits for every earlier call and runs alone, so a read after
// an edit sees the edit. Results are recorded in call order either way.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
)

// toolConcurrency bounds how many safe calls run at once
// (ONLYBASH_MAX_TOOL_USE_CONCURRENCY, default 8; 1 runs every call in order).
func toolConcurrency() int {
	for _, name := range []string{envvar.ToolConcurrency, "ONLYBASH_TOOL_CONCURRENCY"} {
		if n, ok := envvar.Int(name); ok && n > 0 {
			return n
		}
	}
	return 8
}

// concurrentSafe reports whether a call may run beside its neighbours: it
// only reads, and its permission check decides without asking anyone.
func (e *EngineImpl) concurrentSafe(cfg *Config, ws *Workspace, call model.ToolCall) bool {
	if hookConcerns(cfg, call) || asksAboutCall(cfg, call) {
		return false // its hooks see the calls before it finished
	}
	var args map[string]any
	if call.Arguments != "" && json.Unmarshal([]byte(call.Arguments), &args) != nil {
		return false
	}
	str := func(k string) string { s, _ := args[k].(string); return s }
	switch call.Name {
	case "read", viewImageName:
		path := str("path")
		if path == "" || ws == nil {
			return false
		}
		abs, err := resolveWorkspacePath(ws, cfg, path)
		if err != nil {
			return false
		}
		d, _ := cfg.Rules.decide(call.Name, abs, cfg.Workspace)
		k := findOwnKeys()
		return d != ruleAsk && !k.is(abs)
	case "web_fetch":
		return !e.wouldAsk(cfg, permWeb, "web_fetch", str("url"), false)
	case "web_search":
		return !e.wouldAsk(cfg, permWeb, "web_search", str("query"), false)
	case "bash":
		for k := range args {
			if strings.EqualFold(k, "unsandboxed") {
				return false
			}
		}
		cmd := str("command")
		if cmd == "" || ws == nil || args["run_in_background"] == true || args["background"] == true || !readOnlyCommand(cmd, cfg.Workspace) {
			return false
		}
		return !e.wouldAsk(cfg, permExec, "bash", cmd, commandSensitive(cfg, cmd, networkAllowed(cfg), ws.Workspace))
	case "session_status":
		switch str("action") {
		case "", "status", "output", "list", "hosts":
			return true
		}
	case "shell_output":
		return args["block"] != true
	}
	return false
}

// hintedRead reports whether a call is to an MCP tool that only reads, as its
// server says, and nobody is asked about it.
func (e *EngineImpl) hintedRead(cfg *Config, tools *toolRegistry, call model.ToolCall) bool {
	call, _ = tools.resolveMCP(call)
	t, ok := tools.tools[call.Name]
	if !ok {
		t, ok = tools.deferred(call.Name)
	}
	return ok && t.reads && !hookConcerns(cfg, call) && !asksAboutCall(cfg, call) && !e.wouldAsk(cfg, permExternal, call.Name, call.Arguments, false)
}

// wouldAsk mirrors permit's decision without acting on it: true when the
// call would go to a person (or an approval gate) before running. It errs
// towards true, which only costs concurrency.
func (e *EngineImpl) wouldAsk(cfg *Config, class permClass, tool, detail string, sensitive bool) bool {
	mode := effectiveMode(cfg)
	decision, _ := cfg.Rules.decide(tool, detail, cfg.Workspace)
	switch {
	case decision == ruleDeny:
		return false
	case class == permExec && criticalRemoval(cfg, detail) != "":
		return true
	case decision == ruleAsk || cfg.asksAnyway(class, detail) || class == permExec && keysInCommand(detail, cfg.Workspace) != "":
		return true
	case mode == core.PermBypass:
		return false
	case mode == core.PermAuto && cfg.Judge != nil && (decision != ruleAllow || cfg.judged(class, tool, detail)) && needsJudge(cfg, class, detail):
		return true // the judge may say no, which can be a question
	case decision == ruleAllow && (mode != core.PermPlan || (class != permEdit && class != permExec)):
		return false
	}
	switch mode {
	case core.PermPlan:
		return !(class == permWeb || (class == permExec && readOnlyCommand(detail, cfg.Workspace)))
	case core.PermAcceptEdits:
		return !(class == permEdit || (class == permExec && (readOnlyCommand(detail, cfg.Workspace) || changesOwnFiles(cfg, detail))))
	case core.PermManual, core.PermDontAsk:
		return !(class == permExec && readOnlyCommand(detail, cfg.Workspace))
	}
	policy := e.approvalPolicy(cfg)
	return policy == core.ApprovalAlways || (sensitive && policy != core.ApprovalNever)
}

// startGroup starts the run of safe calls beginning at calls[i] when there
// are at least two of them, at most toolConcurrency at a time, and adds them
// to pending. Calls already pending (subagents) end the run.
func (e *EngineImpl) startGroup(ctx context.Context, cfg *Config, st *runState, calls []model.ToolCall, i int, pending map[string]*pendingCall) {
	limit := toolConcurrency()
	if limit < 2 {
		return
	}
	j := i
	for j < len(calls) && pending[calls[j].ID] == nil && (e.concurrentSafe(cfg, st.ws, calls[j]) || e.hintedRead(cfg, st.tools, calls[j])) {
		j++
	}
	if j-i < 2 {
		return
	}
	sem := make(chan struct{}, limit)
	for _, c := range calls[i:j] {
		p := &pendingCall{done: make(chan struct{})}
		pending[c.ID] = p
		go func(c model.ToolCall) {
			defer close(p.done)
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
			}
			defer func() {
				select {
				case <-sem:
				default:
				}
			}()
			p.out, p.payload = e.runToolCall(ctx, cfg, st, c)
		}(c)
	}
}
