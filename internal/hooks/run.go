package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/termtext"
)

const (
	maxParallel = 8
	maxOutput   = 1 << 20
)

// Request is one event of a run.
type Request struct {
	Event          string
	SessionID      string
	TaskID         string
	TranscriptPath string
	PermissionMode string // OnlyBash's name
	Model          string
	AgentID        string // set in a subagent

	// Tool events. Input holds the arguments with OnlyBash's field names.
	Tool       string
	ToolCallID string
	Input      json.RawMessage
	Response   any
	Error      string
	DurationMS int64

	Prompt      string // UserPromptSubmit
	StopActive  bool   // Stop, SubagentStop
	LastMessage string
}

// Decision is what the hooks of one event decided together.
type Decision string

const (
	None  Decision = ""
	Allow Decision = "allow"
	Ask   Decision = "ask"
	// Block refuses the action (or, for Stop, keeps the run going).
	Block Decision = "block"
)

// Outcome combines the results of an event's hooks.
type Outcome struct {
	Decision Decision
	Reason   string
	// Input replaces the call's arguments (OnlyBash's names); nil keeps them.
	Input json.RawMessage
	// Context is text for the model.
	Context []string
}

// Emit records an event of the run (hook.started, hook.finished,
// hooks.withheld). It is called from several goroutines.
type Emit func(kind string, data map[string]any)

// RuleMatch reports whether a permission rule covers a tool call, as an ask
// rule would, and true when the call cannot be read well enough to tell.
type RuleMatch func(rule, tool string, input json.RawMessage) bool

// Runner runs the approved hooks of a Set for one agent run.
type Runner struct {
	set   *Set
	cwd   string
	match RuleMatch

	mu       sync.Mutex
	reported map[string]bool // sources already reported as changed
}

// NewRunner returns a Runner for a run working in cwd.
func NewRunner(set *Set, cwd string, match RuleMatch) *Runner {
	return &Runner{set: set, cwd: cwd, match: match, reported: map[string]bool{}}
}

type job struct {
	src *Source
	h   Handler
}

// jobs are the approved handlers an event concerns, in file order.
func (r *Runner) jobs(event, tool string, input json.RawMessage) []job {
	var out []job
	seen := map[string]bool{}
	for i := range r.set.Sources {
		src := &r.set.Sources[i]
		if src.Status != StatusApproved {
			continue
		}
		for _, h := range src.Handlers {
			if h.Event != event || h.State == StateUnsupported || h.State == StateInvalid && !h.failsClosed() {
				continue
			}
			if toolEvent(event) && (!h.matchesTool(tool) ||
				h.If != "" && h.State == "" && r.match != nil && !r.match(h.If, tool, input)) {
				continue
			}
			// Identical hooks run once.
			// Plugins share command lines that name different files.
			key := string(encode([]any{src.Plugin, h.State, h.Command, h.hasArgs, h.Args, h.timeout(), h.OnFailure}))
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, job{src, h})
		}
	}
	return out
}

// Matches reports whether any hook concerns the event.
func (r *Runner) Matches(event, tool string, input json.RawMessage) bool {
	return len(r.jobs(event, tool, input)) > 0
}

// result is one hook's answer.
type result struct {
	decision Decision
	reason   string
	input    json.RawMessage
	context  string
}

// Run runs the event's hooks, at most eight at once, and combines them:
// block wins over ask, ask over allow. It returns when all have finished.
func (r *Runner) Run(ctx context.Context, req Request, emit Emit) Outcome {
	jobs := r.jobs(req.Event, req.Tool, req.Input)
	if len(jobs) == 0 {
		return Outcome{}
	}
	stdin := string(r.document(req))
	results := make([]result, len(jobs))
	sem := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = r.one(ctx, req, j, stdin, emit)
		}()
	}
	wg.Wait()
	return combine(results)
}

func combine(results []result) Outcome {
	var out Outcome
	rewriter := -1
	for i, res := range results {
		if res.input != nil {
			rewriter = i // the last in file order wins
		}
		if res.context != "" {
			out.Context = append(out.Context, res.context)
		}
	}
	if rewriter >= 0 {
		out.Input = results[rewriter].input
	}
	var reasons []string
	for i, res := range results {
		d := res.decision
		if d == Allow && rewriter >= 0 && i != rewriter {
			continue // it allowed arguments that will not be used
		}
		if rank(d) > rank(out.Decision) {
			out.Decision, reasons = d, nil
		}
		if d == out.Decision && res.reason != "" {
			reasons = append(reasons, res.reason)
		}
	}
	out.Reason = strings.Join(reasons, "\n")
	return out
}

func rank(d Decision) int {
	return slices.Index([]Decision{None, Allow, Ask, Block}, d)
}

// document is the JSON object a hook reads on stdin.
func (r *Runner) document(req Request) json.RawMessage {
	mode := req.PermissionMode
	if mode == "manual" {
		mode = "default"
	}
	doc := map[string]any{
		"session_id": req.SessionID, "prompt_id": req.TaskID, "transcript_path": req.TranscriptPath,
		"cwd": r.cwd, "permission_mode": mode, "model": req.Model, "hook_event_name": req.Event,
	}
	if req.AgentID != "" {
		doc["agent_id"] = req.AgentID
	}
	if toolEvent(req.Event) {
		doc["tool_name"] = ToolName(req.Tool)
		doc["tool_input"] = claudeInput(req.Tool, req.Input)
		doc["tool_use_id"] = req.ToolCallID
	}
	switch req.Event {
	case PostToolUse, PostToolUseFailure:
		doc["tool_response"], doc["duration_ms"] = req.Response, req.DurationMS
		if req.Error != "" {
			doc["error"] = req.Error
		}
	case UserPromptSubmit:
		doc["prompt"] = req.Prompt
	case Stop, SubagentStop:
		doc["stop_hook_active"], doc["last_assistant_message"] = req.StopActive, req.LastMessage
	}
	return encode(doc)
}

// stillPinned compares the scripts the handler would run now with the ones
// that were approved. A script that is new or gone counts as changed.
func (r *Runner) stillPinned(j job) bool {
	switch j.src.Scope {
	case config.ScopeManaged:
		return true
	case ScopePlugin: // every file: a script may load others beside it
		return j.src.verify() == nil
	}
	pl := userPlaces()
	if j.src.Scope != config.ScopeUser {
		pl = projectPlaces(r.set.dir, r.cwd)
	}
	now, err := j.h.pin(pl)
	if err != nil {
		return false
	}
	was := map[string]string{}
	for _, w := range j.h.words() {
		if sum, ok := j.src.Files[w]; ok {
			was[w] = sum
		}
	}
	return maps.Equal(was, now)
}

// one runs one hook and reads its answer.
func (r *Runner) one(ctx context.Context, req Request, j job, stdin string, emit Emit) result {
	h := j.h
	fail := func(what string) result {
		if h.failsClosed() {
			return result{decision: Block, reason: fmt.Sprintf("the %s hook %q %s, and it is set to block on failure", h.Event, h.Command, what)}
		}
		return result{}
	}
	base := func() map[string]any {
		d := map[string]any{"event": h.Event, "source": j.src.Label(), "command": termtext.Printable(h.Line())}
		if req.ToolCallID != "" {
			d["tool_call_id"] = req.ToolCallID
		}
		return d
	}
	if h.State == StateInvalid {
		d := base()
		d["outcome"], d["error"] = "invalid", h.Problem
		emit("hook.finished", d)
		return fail("is not valid (" + h.Problem + ")")
	}
	if !r.stillPinned(j) {
		r.mu.Lock()
		first := !r.reported[j.src.Path]
		r.reported[j.src.Path] = true
		r.mu.Unlock()
		if first {
			emit("hooks.withheld", map[string]any{"file": j.src.Label(), "count": 1, "reason": string(StatusChanged), "command": termtext.Printable(h.Line())})
		}
		return fail("was withheld because a script it runs changed since it was approved")
	}
	if ctx.Err() != nil {
		return result{decision: Block, reason: "the run was cancelled"}
	}
	emit("hook.started", base())
	started := time.Now()
	res, err := r.exec(ctx, j, stdin)
	d := base()
	d["duration_ms"] = max(0, time.Since(started).Milliseconds())
	finish := func(outcome string) {
		d["outcome"] = outcome
		emit("hook.finished", d)
	}
	switch {
	case ctx.Err() != nil:
		finish("cancelled")
		return result{decision: Block, reason: "the run was cancelled"}
	case err != nil:
		d["error"] = err.Error()
		finish("error")
		return fail("could not be started")
	case res.TimedOut:
		finish("timeout")
		return fail(fmt.Sprintf("took longer than %s", h.timeout()))
	}
	d["exit_code"] = res.ExitCode
	switch res.ExitCode {
	case 0:
	case 2:
		finish("block")
		reason := strings.TrimSpace(res.Stderr)
		if reason == "" {
			reason = fmt.Sprintf("the %s hook %q gave no reason", h.Event, h.Command)
		}
		return result{decision: Block, reason: reason}
	default:
		finish("error")
		return fail(fmt.Sprintf("exited with code %d", res.ExitCode))
	}
	ans, err := readAnswer(h.Event, req.Tool, res.Stdout)
	if err != nil {
		d["error"] = err.Error()
		finish("bad_output")
		return fail("answered with JSON that cannot be used")
	}
	if len(ans.ignored) > 0 {
		d["ignored_fields"] = ans.ignored
	}
	if ans.message != "" {
		d["message"] = ans.message
	}
	if ans.decision != None {
		finish(string(ans.decision))
	} else {
		finish("ok")
	}
	return ans.result
}

// keptEnv is the environment a hook gets: never the daemon's keys.
func keptEnv() []string {
	keep := []string{"PATH", "HOME", "USER", "SHELL", "LANG", "TMPDIR", "CLAUDE_PROJECT_DIR", "ONLYBASH_PROJECT_DIR"}
	if runtime.GOOS == "windows" {
		keep = append(keep, "USERPROFILE", "USERNAME", "SystemRoot", "SYSTEMROOT", "ComSpec", "PATHEXT", "TEMP", "TMP")
	}
	for _, kv := range os.Environ() {
		if name, _, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(name, "LC_") {
			keep = append(keep, name)
		}
	}
	return keep
}

func (r *Runner) exec(ctx context.Context, j job, stdin string) (*sandbox.ExecResult, error) {
	h := j.h
	dir := r.set.dir
	if dir == "" {
		dir = r.cwd
	}
	env, allowed := maps.Clone(j.src.env), keptEnv()
	if env == nil {
		env = map[string]string{}
	}
	env["CLAUDE_PROJECT_DIR"], env["ONLYBASH_PROJECT_DIR"] = dir, dir
	var vars []string
	for k, v := range env {
		allowed, vars = append(allowed, k), append(vars, "${"+k+"}", v)
	}
	command := h.Command
	if h.hasArgs { // the program and its arguments, with no shell reading them
		expand := strings.NewReplacer(vars...).Replace
		// Quoted even when plain: a bare word could be a shell keyword.
		quote := func(s string) string { return "'" + strings.ReplaceAll(expand(s), "'", `'\''`) + "'" }
		command = quote(h.Command)
		for _, a := range h.Args {
			command += " " + quote(a)
		}
	}
	local := sandbox.NewLocal(sandbox.Policy{Workspace: r.cwd, AllowedEnv: allowed})
	defer local.Close()
	res, err := local.Exec(ctx, sandbox.ExecRequest{
		Command: command, Stdin: stdin, Timeout: h.timeout(), MaxOutput: maxOutput,
		Env: env,
	})
	if errors.Is(err, exec.ErrWaitDelay) && res != nil {
		return res, nil // it exited 0 and left a child holding its output
	}
	return res, err
}

type answer struct {
	result
	message string
	ignored []string
}

// readAnswer reads the stdout of a hook that exited 0: one JSON object, or
// plain text, which is context for UserPromptSubmit and dropped otherwise.
func readAnswer(event, tool, stdout string) (answer, error) {
	var a answer
	text := strings.TrimSpace(stdout)
	if !strings.HasPrefix(text, "{") {
		if event == UserPromptSubmit {
			a.context = text
		}
		return a, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &top); err != nil {
		return a, fmt.Errorf("not one JSON object: %w", err)
	}
	var firstErr error
	take := func(m map[string]json.RawMessage, key string, dst any) {
		v, ok := m[key]
		delete(m, key)
		if ok && string(v) != "null" {
			if err := json.Unmarshal(v, dst); err != nil && firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	var decision, reason, stopReason, hookEvent, permission, permissionReason, extra string
	var specific, verdict map[string]json.RawMessage
	var updated json.RawMessage
	take(top, "decision", &decision)
	take(top, "reason", &reason)
	take(top, "systemMessage", &a.message)
	take(top, "hookSpecificOutput", &specific)
	goOn := true
	if event == PreToolUse {
		take(top, "continue", &goOn)
		take(top, "stopReason", &stopReason)
	}
	take(specific, "hookEventName", &hookEvent)
	switch event {
	case PreToolUse:
		take(specific, "permissionDecision", &permission)
		take(specific, "permissionDecisionReason", &permissionReason)
		take(specific, "updatedInput", &updated)
		take(specific, "additionalContext", &extra)
	case PermissionRequest:
		take(specific, "decision", &verdict)
	case PostToolUse, PostToolUseFailure, UserPromptSubmit:
		take(specific, "additionalContext", &extra)
	}
	if firstErr != nil {
		return a, firstErr
	}
	if hookEvent != "" && hookEvent != event {
		return a, fmt.Errorf("hookSpecificOutput is for %s", hookEvent)
	}
	a.context = strings.TrimSpace(extra)

	set := func(d Decision, why string) {
		if rank(d) > rank(a.decision) {
			a.decision, a.reason = d, strings.TrimSpace(why)
		}
	}
	switch decision {
	case "":
	case "block":
		set(Block, reason)
	case "approve": // Claude Code's older name for allow
		if event == PreToolUse {
			set(Allow, reason)
		}
	default:
		return a, fmt.Errorf("decision %q is not known", decision)
	}
	if !goOn {
		set(Block, firstOf(stopReason, reason))
	}
	switch permission {
	case "":
	case "allow":
		set(Allow, permissionReason)
	case "ask":
		set(Ask, permissionReason)
	case "deny":
		set(Block, permissionReason)
	default:
		return a, fmt.Errorf("permissionDecision %q is not known", permission)
	}
	if updated != nil {
		in, ok := ownInput(tool, updated)
		if !ok {
			return a, errors.New("updatedInput must be an object")
		}
		a.input = in
	}
	if verdict != nil {
		var behavior, message string
		take(verdict, "behavior", &behavior)
		take(verdict, "message", &message)
		if firstErr != nil {
			return a, firstErr
		}
		switch behavior {
		case "allow":
			set(Allow, message)
		case "deny":
			set(Block, message)
		default:
			return a, fmt.Errorf("decision.behavior %q is not known", behavior)
		}
		for k := range verdict {
			a.ignored = append(a.ignored, "hookSpecificOutput.decision."+k)
		}
	}
	if a.decision == Block && a.reason == "" {
		a.reason = fmt.Sprintf("a %s hook gave no reason", event)
	}
	for k := range top {
		a.ignored = append(a.ignored, k)
	}
	for k := range specific {
		a.ignored = append(a.ignored, "hookSpecificOutput."+k)
	}
	slices.Sort(a.ignored)
	return a, nil
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
