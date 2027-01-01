package hooks

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/shell"
	"github.com/jymchng/onlybash/internal/termtext"
)

const (
	maxParallel = 8
	maxOutput   = 1 << 20
	maxShown    = 10_000 // characters of its output in hook.finished
	maxTold     = 500    // characters of a failure said to the person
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
	AgentType      string // the name of the subagent, or of --agent
	Effort         string // "" when none is set
	ContextWindow  int    // of the model in tokens, 0 when not known
	Scratchpad     string // the session's folder for temporary files
	// More are the event's other input fields, by name.
	More map[string]any

	// Tool events. Input holds the arguments with OnlyBash's field names.
	Tool       string
	ToolCallID string
	Input      json.RawMessage
	Response   any
	Error      string
	DurationMS int64
	// ByCommand marks an edit or write that a command does or did: hooks that
	// are on bash too hear of the command, not of this.
	ByCommand bool

	Prompt      string // UserPromptSubmit
	StopActive  bool   // Stop, SubagentStop
	LastMessage string // these and StopFailure, which has the error's text
	Reason      string // PermissionDenied
	Summary     string // PostCompact

	// Kind is what a session event's matcher is tested against: the source
	// of SessionStart, the reason of SessionEnd, the trigger of PreCompact,
	// the type of Notification, the type of a StopFailure's error (Error has
	// its details), the subagent's type, why instructions were loaded, the
	// command of UserPromptExpansion, the source of an Interrupt, the trigger of Setup, the model a
	// conversation changes to, a changed file's name, which settings changed
	// ("" for a model when its usual name is not known: then every
	// hook runs).
	Kind string
	// SessionTitle (a name that the person or a hook gave), SinceResponse (seconds) and ContextTokens tell a
	// SessionStart hook about the conversation; the last two on resume only.
	SessionTitle  string
	SinceResponse int64
	ContextTokens int
	Instructions  string // PreCompact: what the person typed after /compact

	// Ask sends a prompt hook's question to a model, "" for the run's own.
	Ask func(ctx context.Context, model, prompt string) (string, error)
	// Agent has a subagent of the run answer an agent hook's question.
	Agent func(ctx context.Context, model, prompt string) (string, error)
	// CallTool calls a tool of a connected MCP server.
	CallTool func(ctx context.Context, server, tool string, args json.RawMessage) (text string, isError bool, err error)
	Message  string // Notification
}

// Decision is what the hooks of one event decided together.
type Decision string

const (
	None  Decision = ""
	Allow Decision = "allow"
	Ask   Decision = "ask"
	// Defer puts a tool call off (PreToolUse in print mode).
	Defer Decision = "defer"
	// Block refuses the action (or, for Stop, keeps the run going).
	Block Decision = "block"
)

// Outcome combines the results of an event's hooks.
type Outcome struct {
	Decision Decision
	Reason   string
	// Input replaces the call's arguments (OnlyBash's names); nil keeps them.
	Input json.RawMessage
	// Updates are the changes to the permissions that go with an Allow of
	// PermissionRequest.
	Updates []Update
	// Output replaces what the model reads of a PostToolUse call; nil keeps it.
	Output json.RawMessage
	// Retry tells the model that it may try a call again that auto mode denied.
	Retry bool
	// Stop ends the turn: a PermissionRequest hook's "interrupt": true, or
	// "continue": false when a teammate is about to stop with an open task.
	Stop       bool
	StopReason string
	// Failed names a hook that gave no answer, where that refuses nothing.
	Failed string
	// Context is text for the model.
	Context []string
	// Title is the name a SessionStart or UserPromptSubmit hook gives the session.
	Title string
	// FirstMessage is the user message with which a SessionStart hook has a
	// print-mode conversation begin; ReloadSkills has the skills read again.
	FirstMessage string
	ReloadSkills bool
	// Watch are the further files whose changes FileChanged hooks hear of, nil
	// when no hook said.
	Watch *[]string
	// Worktree is where a WorktreeCreate hook made one.
	Worktree string
	// Action is an elicitation hook's: accept, with Content, or cancel. Block is
	// its decline.
	Action  string
	Content map[string]any
	// Display takes the place of a MessageDisplay hook's text on the screen; nil
	// leaves it.
	Display *string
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
	// Async keeps the async hooks, and Session is whose they are: they end
	// with it. A subagent's are its main conversation's.
	Env     map[string]string // of --settings
	Async   *Async
	Session string
	InUse   *InUse // the skills whose hooks run
	EnvDir  string // where the conversation keeps what hooks write to CLAUDE_ENV_FILE
	// Show says of which events the output goes into hook.finished, for a
	// client that prints it (-p --output-format stream-json).
	Show func(event string) bool
	// Rewake tells the conversation what an asyncRewake hook found.
	Rewake func(event, text string)
	Alone  bool // alone.go
	// Tell has the conversation read what an async hook said with its next request.
	Tell func(event, text string)

	mu       sync.Mutex
	reported map[string]bool // sources already reported as changed
}

// NewRunner returns a Runner for a run working in cwd.
func NewRunner(set *Set, cwd string, match RuleMatch) *Runner {
	return &Runner{set: set, cwd: cwd, match: match, Async: &Async{}, InUse: &InUse{}, reported: map[string]bool{}}
}

type job struct {
	src   *Source
	h     Handler
	at    int // its place in src
	limit time.Duration
	env   string // its CLAUDE_ENV_FILE
}

// jobs are the approved handlers an event concerns, in file order. For a
// session event, tool is the Kind. byCommand is Request.ByCommand.
func (r *Runner) jobs(event, tool string, input json.RawMessage, byCommand bool) []job {
	var out []job
	seen := map[string]bool{}
	for i := range r.set.Sources {
		src := &r.set.Sources[i]
		if src.Status != StatusApproved {
			continue
		}
		for at, h := range src.Handlers {
			if h.Event != event || !r.runsNow(src, at) || h.State == StateUnsupported || h.State == StateUnapproved || h.State == StateInvalid && !h.failsClosed() {
				continue
			}
			if toolEvent(event) && (!r.about(h, tool, input) || byCommand && !h.onFiles(tool)) {
				continue
			}
			unnamed := tool == "" && (event == PreModelSwitch || event == PostModelSwitch)
			if kindEvent(event) && h.match != nil && !unnamed && !h.match(tool) {
				continue
			}
			// Identical hooks run once.
			// Plugins share command lines that name different files.
			key := string(encode([]any{src.Plugin, h.State, h.URL, h.headers, h.EnvVars, h.Async, h.Command, h.Shell, h.hasArgs, h.Args, h.timeout(), h.OnFailure,
				h.Type, h.Server, h.Tool, h.Input, h.Prompt, h.Model, h.ContinueOnBlock, h.AsyncRewake}))
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, job{src: src, h: h, at: at, limit: h.timeout()})
		}
	}
	if event == SessionEnd {
		limitSessionEnd(out)
	}
	return out
}

// limitSessionEnd gives SessionEnd hooks their shared budget, as Claude Code:
// 1.5 seconds, or the longest timeout in a settings file (a plugin's does not
// count), at most a minute; the environment variable overrides both.
func limitSessionEnd(jobs []job) {
	budget, set := sessionEndTimeout()
	for _, j := range jobs {
		if !set && j.src.Scope != ScopePlugin && !j.h.Async {
			budget = max(budget, min(j.limit, sessionEndMax))
		}
	}
	for i := range jobs {
		if jobs[i].h.Async {
			continue
		}
		jobs[i].limit = min(jobs[i].limit, budget)
	}
}

// Matches reports whether any hook concerns the event.
func (r *Runner) Matches(event, tool string, input json.RawMessage) bool {
	return len(r.jobs(event, tool, input, false)) > 0 || r.Alone && event == PreToolUse && r.heldBack(tool, input) != ""
}

// result is one hook's answer.
type result struct {
	decision Decision
	reason   string
	input    json.RawMessage
	updates  []Update
	output   json.RawMessage
	retry    bool
	stop     bool
	stopWhy  string
	failed   string
	context  string
	title    string
	first    string
	reload   bool
	watch    *[]string
	worktree string
	action   string
	content  map[string]any
	display  *string
}

// Run runs the event's hooks, at most eight at once, and combines them:
// block wins over ask, ask over allow. It returns when all have finished.
func (r *Runner) Run(ctx context.Context, req Request, emit Emit) Outcome {
	about := req.Tool
	if kindEvent(req.Event) {
		about = req.Kind
	}
	if r.Alone && req.Event == PreToolUse {
		if why := r.heldBack(about, req.Input); why != "" {
			return Outcome{Decision: Block, Reason: "a hook for this command cannot run here: " + why}
		}
	}
	jobs := r.jobs(req.Event, about, req.Input, req.ByCommand)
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
		if res.output != nil {
			out.Output = res.output
		}
		out.Retry = out.Retry || res.retry
		out.Failed = firstOf(out.Failed, res.failed)
		if res.stop {
			out.Stop, out.StopReason = true, firstOf(out.StopReason, res.stopWhy)
		}
		if res.context != "" {
			out.Context = append(out.Context, res.context)
		}
		if res.title != "" {
			out.Title = res.title
		}
		if res.first != "" {
			out.FirstMessage = res.first
		}
		out.ReloadSkills = out.ReloadSkills || res.reload
		if res.watch != nil {
			if out.Watch == nil {
				out.Watch = &[]string{}
			}
			*out.Watch = append(*out.Watch, *res.watch...)
		}
		if res.worktree != "" {
			out.Worktree = res.worktree
		}
		if res.action != "" {
			out.Action, out.Content = res.action, res.content
		}
		if res.display != nil {
			out.Display = res.display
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
	if out.Decision == Allow {
		for _, res := range results {
			out.Updates = append(out.Updates, res.updates...)
		}
	}
	return out
}

func rank(d Decision) int {
	return slices.Index([]Decision{None, Allow, Ask, Defer, Block}, d)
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
	maps.Copy(doc, req.More)
	for name, v := range map[string]string{"agent_id": req.AgentID, "agent_type": req.AgentType, "scratchpad_dir": req.Scratchpad} {
		if v != "" {
			doc[name] = v
		}
	}
	if req.Effort != "" {
		doc["effort"] = map[string]string{"level": req.Effort}
	}
	if req.ContextWindow > 0 {
		doc["context_window"] = map[string]int{"context_window_size": req.ContextWindow}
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
	case PermissionDenied:
		doc["reason"] = req.Reason
	case UserPromptSubmit, UserPromptExpansion:
		doc["prompt"] = req.Prompt
		if req.Event == UserPromptSubmit && req.SessionTitle != "" {
			doc["session_title"] = req.SessionTitle
		}
	case PostCompact:
		doc["trigger"], doc["compact_summary"] = req.Kind, req.Summary
	case InstructionsLoaded:
		doc["load_reason"] = req.Kind
	case ConfigChange, DirectoryAdded:
		doc["source"] = req.Kind
	case Interrupt:
		doc["source"], doc["reason"] = req.Kind, req.Reason
	case Stop, SubagentStop:
		doc["stop_hook_active"], doc["last_assistant_message"] = req.StopActive, req.LastMessage
	case Setup:
		doc["trigger"] = req.Kind
	case SessionStart:
		doc["source"] = req.Kind
		if req.SessionTitle != "" {
			doc["session_title"] = req.SessionTitle
		}
		if req.ContextTokens > 0 {
			doc["seconds_since_last_response"], doc["context_tokens"] = req.SinceResponse, req.ContextTokens
		}
	case SessionEnd:
		doc["reason"] = req.Kind
	case PreCompact:
		doc["trigger"], doc["custom_instructions"] = req.Kind, nil
		if req.Instructions != "" {
			doc["custom_instructions"] = req.Instructions
		}
	case StopFailure:
		doc["error"], doc["last_assistant_message"] = req.Kind, req.LastMessage
		if req.Error != "" {
			doc["error_details"] = req.Error
		}
	case Notification:
		doc["notification_type"], doc["message"] = req.Kind, req.Message
	}
	return encode(doc)
}

// stillPinned compares the scripts the handler would run now with the ones
// that were approved. A script that is new or gone counts as changed.
func (r *Runner) stillPinned(j job) bool {
	switch j.src.Scope {
	case config.ScopeManaged, config.ScopeFlag: // nothing was pinned
		return true
	case ScopePlugin: // every file: a script may load others beside it
		return j.src.verify() == nil
	}
	pl := userPlaces()
	if j.src.Scope != config.ScopeUser {
		pl = projectPlaces(r.set.dir, r.cwd)
		if at := j.src.Added; at != "" { // its own scripts were pinned; variables and relative paths still mean the project
			pl.Roots = append(pl.Roots, projectPlaces(at, at).Roots...)
		}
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
		if h.Event == WorktreeCreate || h.Event == WorktreeRemove {
			return result{decision: Block, reason: fmt.Sprintf("the %s hook %q %s", h.Event, h.name(), what)}
		}
		if h.failsClosed() {
			return result{decision: Block, reason: fmt.Sprintf("the %s hook %q %s, and it is set to block on failure", h.Event, h.name(), what)}
		}
		return result{failed: fmt.Sprintf("the hook %q %s", h.name(), what)}
	}
	missed := func(what string) result { // there is no answer that counts
		res := fail(what)
		if j.src.Scope == config.ScopeManaged && res.decision != Block {
			emit("hook.missed", map[string]any{"event": h.Event, "source": j.src.Label(), "name": termtext.Printable(h.name()), "why": termtext.Printable(what)})
		}
		return res
	}
	noAnswer := func(what string) result { // it did not run, or not to its end
		if r.Alone && h.Event == PreToolUse {
			return result{decision: Block, reason: fmt.Sprintf("the %s hook %q %s", h.Event, h.name(), what)}
		}
		return missed(what)
	}
	// What went wrong with a session event's hook is said to the person: no
	// tool call or prompt shows it.
	told := h.Event == SessionStart || h.Event == SessionEnd || h.Event == PreCompact || h.Event == SubagentStart || h.Event == PostModelSwitch || h.Event == FileChanged || h.Event == ConfigChange || h.Event == CwdChanged || h.Event == DirectoryAdded
	broke := "could not be started"
	away := h.Type == typeHTTP || h.Type == typeMCP || h.judged()
	if away { // the person cannot see that a server is away
		told, broke = !silent(h.Event) && h.Event != PreSkillShellCommand, "got no usable answer"
	}
	id := ""
	if r.Show != nil && r.Show(h.Event) {
		id = core.NewID("hook_")
	}
	base := func() map[string]any {
		d := map[string]any{"event": h.Event, "source": j.src.Label(), "command": termtext.Printable(h.Line())}
		if id != "" {
			if d["hook_id"], d["hook_name"] = id, h.Event; req.Kind+req.Tool != "" {
				d["hook_name"] = h.Event + ":" + req.Kind + ToolName(req.Tool)
			}
		}
		if req.ToolCallID != "" {
			d["tool_call_id"] = req.ToolCallID
		}
		return d
	}
	if h.State == StateInvalid {
		d := base()
		d["outcome"], d["error"] = "invalid", h.Problem
		emit("hook.finished", d)
		return missed("is not valid (" + h.Problem + ")")
	}
	if !r.stillPinned(j) {
		r.mu.Lock()
		first := !r.reported[j.src.Path]
		r.reported[j.src.Path] = true
		r.mu.Unlock()
		if first {
			emit("hooks.withheld", map[string]any{"file": j.src.Label(), "count": 1, "reason": string(StatusChanged), "command": termtext.Printable(h.Line())})
		}
		return missed("was withheld because a script it runs changed since it was approved")
	}
	if ctx.Err() != nil {
		return result{decision: Block, reason: "the run was cancelled"}
	}
	j.env = r.envFile(&j, &req)
	if h.Async {
		r.Async.start(r.Session, func(ctx context.Context) {
			res, err := r.exec(ctx, j, stdin)
			if err != nil && ctx.Err() == nil {
				slog.Warn("async hook", "event", h.Event, "source", j.src.Label(), "err", err)
			}
			if err == nil && res.ExitCode == 0 && !res.TimedOut {
				r.ranWell(j)
				if said := shown(asyncSaid(h.Event, res.Stdout)); said != "" && ctx.Err() == nil && r.Tell != nil {
					r.Tell(h.Event, said)
				}
			}
			if h.AsyncRewake && h.Event != SessionEnd && err == nil && res.ExitCode == 2 && !res.TimedOut && ctx.Err() == nil && r.Rewake != nil {
				said := firstOf(strings.TrimSpace(res.Stderr), strings.TrimSpace(res.Stdout))
				r.Rewake(h.Event, fmt.Sprintf("The background %s hook %q the user configured reports a problem:\n%s", h.Event, h.name(), shown(firstOf(said, "(it printed nothing)"))))
			}
		})
		d := base()
		d["outcome"] = "async"
		emit("hook.finished", d)
		return result{}
	}
	emit("hook.started", base())
	started := time.Now()
	run := r.exec
	switch h.Type {
	case typeHTTP:
		run = r.post
	case typeMCP:
		run = func(ctx context.Context, j job, stdin string) (*sandbox.ExecResult, error) {
			return callTool(ctx, j, stdin, req.CallTool)
		}
	case typePrompt:
		run = func(ctx context.Context, j job, stdin string) (*sandbox.ExecResult, error) {
			return ask(ctx, j, stdin, req.Ask)
		}
	case typeAgent:
		run = func(ctx context.Context, j job, stdin string) (*sandbox.ExecResult, error) {
			return investigate(ctx, j, stdin, req.Agent)
		}
	}
	res, err := run(ctx, j, stdin)
	d := base()
	d["duration_ms"] = max(0, time.Since(started).Milliseconds())
	tell := func(what string, res *sandbox.ExecResult) {
		if !told {
			return
		}
		if res != nil && strings.TrimSpace(res.Stderr) != "" {
			what += ": " + strings.Join(strings.Fields(res.Stderr), " ")
		}
		if away {
			what, d["failed"] = termtext.Printable(h.name())+" "+what, true
		}
		if r := []rune(what); len(r) > maxTold {
			what = string(r[:maxTold]) + "…"
		}
		d["message"] = what
	}
	finish := func(outcome string) {
		if left := r.leftOut(j.env); left != "" {
			said, _ := d["message"].(string)
			d["message"] = strings.TrimPrefix(said+"\n"+left, "\n")
		}
		d["outcome"] = outcome
		emit("hook.finished", d)
	}
	switch {
	case ctx.Err() != nil:
		finish("cancelled")
		return result{decision: Block, reason: "the run was cancelled"}
	case err != nil:
		d["error"] = err.Error()
		tell(broke+" ("+err.Error()+")", nil)
		finish("error")
		if away {
			broke += " (" + err.Error() + ")"
		}
		return noAnswer(broke)
	case res.TimedOut:
		tell(fmt.Sprintf("was stopped after %s, its time limit", j.limit), nil)
		finish("timeout")
		if h.Event == PreModelSwitch { // as documented: no answer is a no
			return result{decision: Block, reason: fmt.Sprintf("the %s hook %q took longer than %s", h.Event, h.name(), j.limit)}
		}
		return noAnswer(fmt.Sprintf("took longer than %s", j.limit))
	}
	d["exit_code"] = res.ExitCode
	if !h.judged() && (h.Event != WorktreeCreate || h.Type == typeHTTP) {
		if seq := sequenceIn(res.Stdout); seq != "" {
			d["terminal_sequence"] = seq
		}
	}
	if id != "" {
		d["stdout"], d["stderr"] = shown(res.Stdout), shown(res.Stderr)
	}
	heard := func(ans answer) {
		if d["terminal_sequence"] != nil {
			ans.ignored = slices.DeleteFunc(ans.ignored, func(k string) bool { return k == "terminalSequence" })
		}
		if len(ans.ignored) > 0 {
			d["ignored_fields"] = ans.ignored
		}
		if ans.message != "" && h.Event != PreCompact && !eliciting(h.Event) { // as in Claude Code
			d["message"] = ans.message
		}
	}
	code := res.ExitCode
	said, spoke := besideCode(h, req.Tool, res)
	switch {
	case code == 2 && noScript(h.Event, res):
		code = 127
	case code != 2 && spoke && !h.failsClosed():
		code = 0 // the fields alone decide
	}
	switch code {
	case 0:
	case 2:
		if h.Event == MessageDisplay { // nothing to block, and the text stays as it is
			finish("error")
			return result{}
		}
		if sessionEvent(h.Event) && h.Event != PreCompact || h.Event == PermissionDenied { // nothing to block
			tell("failed (exit code 2)", res)
			heard(said)
			finish("error")
			return said.result
		}
		if said.decision != Block {
			said.reason = strings.TrimSpace(res.Stderr)
		}
		said.decision, said.input = Block, nil
		said.reason = firstOf(said.reason, fmt.Sprintf("the %s hook %q gave no reason", h.Event, h.name()))
		heard(said)
		finish("block")
		return said.result
	default:
		tell(fmt.Sprintf("failed (exit code %d)", res.ExitCode), res)
		finish("error")
		if h.Event == WorktreeCreate || h.Event == WorktreeRemove {
			return fail(fmt.Sprintf("exited with code %d: %s", res.ExitCode, strings.TrimSpace(res.Stderr)))
		}
		if code == 126 || code == 127 { // the shell's, for a program that cannot run
			return noAnswer(fmt.Sprintf("could not be started (exit code %d)", res.ExitCode))
		}
		return fail(fmt.Sprintf("exited with code %d", res.ExitCode))
	}
	if h.Event == SessionEnd || h.Event == Setup || silent(h.Event) { // output is not read
		r.ranWell(j)
		finish("ok")
		return result{}
	}
	ans, err := answer{}, error(nil)
	if h.judged() {
		ans.result, err = readVerdict(h, res.Stdout)
	} else {
		ans, err = readAnswer(h.Event, req.Tool, res.Stdout)
	}
	if err != nil {
		d["error"] = err.Error()
		tell("printed JSON that cannot be used ("+err.Error()+")", nil)
		finish("bad_output")
		return missed("answered with JSON that cannot be used")
	}
	r.ranWell(j)
	heard(ans)
	if ans.decision != None {
		finish(string(ans.decision))
	} else {
		finish("ok")
	}
	return ans.result
}

// shown is a hook's output for hook.finished.
func shown(s string) string {
	if r := []rune(s); len(r) > maxShown {
		return string(r[:maxShown]) + "…"
	}
	return s
}

// silent reports whether nobody hears what the event's hooks say.
func silent(event string) bool {
	return event == Notification || event == StopFailure || event == PostCompact || event == InstructionsLoaded || event == Interrupt
}

// name is how a hook is called in a message.
func (h Handler) name() string {
	switch h.Type {
	case typeHTTP:
		return h.URL
	case typeMCP:
		return h.Server + "/" + h.Tool
	case typePrompt, typeAgent:
		line := []rune(strings.Join(strings.Fields(h.Prompt), " "))
		if len(line) > 80 {
			line = append(line[:79], '…')
		}
		return h.Type + ": " + string(line)
	}
	return h.Command
}

// inBackground bounds the async hooks that run at once; more of them wait.
var inBackground = make(chan struct{}, 2*maxParallel)

// Async holds the async hooks that run.
type Async struct {
	mu     sync.Mutex
	closed bool
	runs   map[*asyncRun]struct{}
	wg     sync.WaitGroup
}

type asyncRun struct {
	session string
	cancel  context.CancelFunc
}

// Background runs hooks that nobody waits for beside the turn. As async hooks
// they end with the session, and a server that stops waits until they are gone.
func (r *Runner) Background(run func(context.Context)) { r.Async.start(r.Session, run) }

func (a *Async) start(session string, run func(context.Context)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	me := &asyncRun{session, cancel}
	if a.runs == nil {
		a.runs = map[*asyncRun]struct{}{}
	}
	a.runs[me] = struct{}{}
	a.wg.Go(func() {
		select {
		case inBackground <- struct{}{}:
			run(ctx)
			<-inBackground
		case <-ctx.Done():
		}
		cancel()
		a.mu.Lock()
		delete(a.runs, me)
		a.mu.Unlock()
	})
}

// End stops the hooks of a session that is over.
func (a *Async) End(session string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for r := range a.runs {
		if r.session == session {
			r.cancel()
		}
	}
}

// Close stops all of them, waits until they are gone and starts no more.
func (a *Async) Close() {
	a.mu.Lock()
	a.closed = true
	for r := range a.runs {
		r.cancel()
	}
	a.mu.Unlock()
	a.Wait()
}

// Wait returns when none runs any more.
func (a *Async) Wait() { a.wg.Wait() }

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
	for name, v := range r.Env {
		if _, set := env[name]; !set {
			env[name] = v
		}
	}
	env["CLAUDE_PROJECT_DIR"], env["ONLYBASH_PROJECT_DIR"] = dir, dir
	env[sandbox.InCommand] = "1"
	if j.env != "" {
		env["CLAUDE_ENV_FILE"] = j.env
	}
	var vars []string
	for k, v := range j.src.options {
		vars = append(vars, "${user_config."+k+"}", v)
		env["CLAUDE_PLUGIN_OPTION_"+strings.ToUpper(k)] = v
	}
	for k, v := range env {
		allowed, vars = append(allowed, k), append(vars, "${"+k+"}", v)
	}
	command, path := h.Command, ""
	if h.Shell != "" {
		path = shell.PowerShell()
		var names []string
		for k := range env {
			names = append(names, "${"+k+"}", "${env:"+k+"}")
		}
		command = strings.NewReplacer(names...).Replace(command)
	}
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
	if r.Session != "" && sandbox.OwnerIn(ctx) == "" {
		ctx = sandbox.For(ctx, r.Session)
	}
	res, err := local.Exec(ctx, sandbox.ExecRequest{
		Command: command, Shell: path, Stdin: stdin, Timeout: j.limit, MaxOutput: maxOutput,
		Env: env,
	})
	if errors.Is(err, exec.ErrWaitDelay) && res != nil {
		return res, nil // it exited 0 and left a child holding its output
	}
	return res, err
}

var ansi = lazyregexp.New(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

type answer struct {
	result
	message string
	ignored []string
}

// readAnswer reads the stdout of a hook that exited 0: one JSON object, or
// plain text, which is context for prompts, SessionStart and PostModelSwitch,
// instructions for PreCompact, and dropped otherwise.
func readAnswer(event, tool, stdout string) (answer, error) {
	var a answer
	text := strings.TrimSpace(stdout)
	if !strings.HasPrefix(text, "{") {
		if event == UserPromptSubmit || event == UserPromptExpansion || event == SessionStart || event == PreCompact || event == PostModelSwitch {
			a.context = text
		}
		if lines := strings.Split(text, "\n"); event == WorktreeCreate {
			a.worktree = strings.TrimSpace(ansi.ReplaceAllString(lines[len(lines)-1], ""))
		}
		return a, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &top); err != nil {
		return a, errs.Errorf("not one JSON object: %w", err)
	}
	var firstErr error
	take := func(m map[string]json.RawMessage, key string, dst any) {
		v, ok := m[key]
		delete(m, key)
		if ok && string(v) != "null" {
			if err := json.Unmarshal(v, dst); err != nil && firstErr == nil {
				firstErr = errs.Errorf("%s: %w", key, err)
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
	if event == PostToolBatch || endsTurn(event) {
		take(top, "continue", &goOn)
		take(top, "stopReason", &stopReason)
	}
	if !goOn && endsTurn(event) {
		a.stop, a.stopWhy = true, cmp.Or(stopReason, reason, "it gave no reason")
	}
	if event == TaskCompleted || event == PreSkillShellCommand || event == TeammateIdle {
		take(top, "continue", &goOn)
		take(top, "stopReason", &a.stopWhy)
		a.stop, goOn = !goOn, true // no decision about the task or the command
	}
	take(specific, "hookEventName", &hookEvent)
	switch event {
	case PreToolUse:
		take(specific, "permissionDecision", &permission)
		take(specific, "permissionDecisionReason", &permissionReason)
		take(specific, "updatedInput", &updated)
		take(specific, "additionalContext", &extra)
	case PreSkillShellCommand:
		take(specific, "permissionDecision", &permission)
		take(specific, "permissionDecisionReason", &permissionReason)
		take(specific, "updatedInput", &updated)
		// It can only refuse: what asks for more does so, too.
		if permission == "ask" || permission == "defer" || updated != nil {
			permission, updated = "deny", nil
			permissionReason = firstOf(permissionReason, "the hook wants to ask you or to change the command, and can only refuse it here")
		}
	case PreModelSwitch:
		take(specific, "permissionDecision", &permission)
		take(specific, "permissionDecisionReason", &permissionReason)
	case PermissionRequest:
		take(specific, "decision", &verdict)
	case PostToolUse:
		take(specific, "additionalContext", &extra)
		take(specific, "updatedToolOutput", &a.output)
		if strings.HasPrefix(tool, "mcp__") {
			var older json.RawMessage // Claude Code's, for these tools only
			if take(specific, "updatedMCPToolOutput", &older); a.output == nil {
				a.output = older
			}
		}
	case UserPromptSubmit:
		take(specific, "additionalContext", &extra)
		take(specific, "sessionTitle", &a.title)
		var hide bool // the message about a blocked prompt never repeats it here
		take(specific, "suppressOriginalPrompt", &hide)
	case PostToolUseFailure, Stop, SubagentStop, UserPromptExpansion, SubagentStart, PostToolBatch, PostModelSwitch:
		take(specific, "additionalContext", &extra)
	case PermissionDenied:
		take(specific, "retry", &a.retry)
	case SessionStart:
		take(specific, "additionalContext", &extra)
		take(specific, "sessionTitle", &a.title)
		take(specific, "initialUserMessage", &a.first)
		take(specific, "reloadSkills", &a.reload)
		take(specific, "watchPaths", &a.watch)
	case FileChanged, CwdChanged:
		take(specific, "watchPaths", &a.watch)
	case WorktreeCreate:
		take(specific, "worktreePath", &a.worktree)
	case Elicitation, ElicitationResult:
		take(specific, "action", &a.action)
		take(specific, "content", &a.content)
	case MessageDisplay:
		take(specific, "displayContent", &a.display)
	}
	if firstErr != nil {
		return a, firstErr
	}
	if hookEvent != "" && hookEvent != event && !(event == PreSkillShellCommand && hookEvent == PreToolUse) {
		return a, errs.Errorf("hookSpecificOutput is for %s", hookEvent)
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
		if event != SessionStart && event != SubagentStart && event != PermissionDenied && event != PostModelSwitch && event != FileChanged && event != CwdChanged && event != WorktreeCreate && event != DirectoryAdded && event != MessageDisplay { // nothing to block
			set(Block, reason)
		}
	case "approve": // Claude Code's older name for allow
		if event == PreToolUse {
			set(Allow, reason)
		}
	default:
		return a, errs.Errorf("decision %q is not known", decision)
	}
	switch atEnd := event == Stop || event == SubagentStop; {
	case atEnd:
		a.message = cmp.Or(a.message, a.stopWhy, a.context) // nothing else shows it
	case !goOn && event != PostToolUse && event != PostToolUseFailure:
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
	case "defer":
		if event != PreToolUse {
			return a, errs.Errorf("permissionDecision \"defer\" is for PreToolUse")
		}
		set(Defer, permissionReason)
	default:
		return a, errs.Errorf("permissionDecision %q is not known", permission)
	}
	switch a.action {
	case "", "accept", "cancel":
	case "decline":
		set(Block, "")
	default:
		return a, errs.Errorf("action %q is not known", a.action)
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
		take(verdict, "interrupt", &a.stop)
		if firstErr != nil {
			return a, firstErr
		}
		switch behavior {
		case "allow":
			set(Allow, message)
			a.stop = !goOn // interrupt is for deny
			var input, updates json.RawMessage
			take(verdict, "updatedInput", &input)
			take(verdict, "updatedPermissions", &updates)
			if err := a.allowed(tool, input, updates); err != nil {
				return a, err
			}
		case "deny":
			set(Block, message)
		default:
			return a, errs.Errorf("decision.behavior %q is not known", behavior)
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

// BatchCall is one call in PostToolBatch's tool_calls. response is what the
// model reads.
func BatchCall(tool, id string, input json.RawMessage, response string) map[string]any {
	return map[string]any{"tool_name": ToolName(tool), "tool_use_id": id, "tool_input": claudeInput(tool, NormalizeInput(tool, input)), "tool_response": response}
}
