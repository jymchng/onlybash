package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// Delegator forwards a subtask to another agent. The runtime only knows this
// interface; how the child is scheduled (local session, fabric message) is
// infrastructure's concern. The child gets its own scoped configuration and
// inherits no privileges from the parent.
type Delegator interface {
	Delegate(ctx context.Context, agentID, input string) (string, error)
}

// Placer is a Delegator that limits how many subagents run at once. Place
// takes a place for one until leave is called, or says why there is none.
type Placer interface {
	Place(ctx context.Context) (leave func(), err error)
}

// DelegationOptions describes how a delegation was requested. They travel on
// the context so the Delegator interface stays stable: infrastructure reads
// them to label the child task and announce it on the parent's event stream.
type DelegationOptions struct {
	// Description is the short (3-5 word) label the model gave the subtask.
	Description string
	// Background is true when the parent did not wait for the child.
	Background bool
	// Isolation is "worktree" (the child gets its own git worktree of the
	// project), "none" (it works in the parent's folder), or "" (the
	// server's default: a worktree when the project is a git repository).
	Isolation string
	// Teammate is the name of a subagent that stays (card #416).
	Teammate string
	// ToolCallID is the parent's tool call that spawned the child, so
	// subagent.* events can be tied to the call's row in a client.
	ToolCallID string
	// Skill is the skill with context: fork that the child runs: its
	// disallowed-tools, effort and model are the child's.
	Skill *skills.Skill
	// Model is the model that the call or a workflow's script asks for, and
	// Schema the JSON Schema that a script wants the answer in.
	Model, Schema string
	// Placed says that the call holds a place for the child already.
	Placed bool
	// MaxTurns ends the child after so many model turns; 0 is no limit.
	MaxTurns int
	// Effort is the level the call asks for; TurnEffort the one that a skill
	// gave the parent's turn.
	Effort, TurnEffort string
	// Hook says that the child answers an agent hook: it asks nobody, starts
	// no subagent and has only the hooks about its own tool calls.
	Hook bool
	// Script names the workflow the child works for: clients show it there.
	Script string
	// Started is called once the child is in the store.
	Started func(child *core.Task)
}

type toolCallIDKey struct{}

// toolCallIDFrom returns the id of the tool call being dispatched on ctx.
//
//go:noinline
func toolCallIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(toolCallIDKey{}).(string)
	return id
}

type delegationOptionsKey struct{}

// WithDelegationOptions returns a context carrying opts.
func WithDelegationOptions(ctx context.Context, opts DelegationOptions) context.Context {
	return context.WithValue(ctx, delegationOptionsKey{}, opts)
}

// DelegationOptionsFrom returns the options stored on ctx, if any.
func DelegationOptionsFrom(ctx context.Context) DelegationOptions {
	opts, _ := ctx.Value(delegationOptionsKey{}).(DelegationOptions)
	return opts
}

// toolResult is the decoded JSON object a tool returns to the model. Every
// tool answers with a JSON object, never a bare scalar.
type toolResult struct {
	Data    map[string]any
	IsError bool
	// stop ends the turn after this tool round: the user said no to a
	// permission prompt and should say what to do instead.
	stop bool
	// hookStop is the text when a hook stopped it, not the person.
	hookStop string
	// images are shown to the model with the result (PRD-073).
	images []ImageRef
	// refused marks a call that a rule, the person or a hook did not let
	// run, so no hook hears that it failed.
	refused bool
	// refusal says why in parts, for a client (why_refused.go).
	refusal map[string]any
	// deferred marks a call that a hook put off (defer.go): no client hears
	// that it began or ended.
	deferred bool
	// redo are the arguments with which a PermissionRequest hook wants the call
	// started again (hook_updates.go).
	redo json.RawMessage
	// fitted: the text is within a limit of its own, longer perhaps than
	// that of other results, and is not cut again.
	fitted bool
	// found says for the person how much a language server found wrong.
	found string
	// changes are the files that a command changed (bash_changes.go).
	changes *snapshot.Changes
	// instructions are the files added to the result (scoped.go).
	instructions []string
	// hosts are those the sandbox did not let the command connect to.
	hosts []string
	// asked: a question reached the person, whatever the answer.
	asked bool
}

//go:noinline
func newResult() toolResult { return toolResult{Data: map[string]any{}} }

// errorResult is the result of a call that failed or was refused. Not inlined:
// a copy in each of its calls costs binary size, and only failures come here.
//
//go:noinline
func errorResult(format string, args ...any) toolResult {
	return toolResult{Data: map[string]any{"error": fmt.Sprintf(format, args...)}, IsError: true}
}

// encode renders the result as compact JSON, coercing non-JSON Go values.
func (r toolResult) encode() string {
	if r.Data == nil {
		r.Data = map[string]any{}
	}
	if r.IsError {
		if _, ok := r.Data["error"]; !ok {
			r.Data["error"] = "tool failed"
		}
		r.Data["ok"] = false
	} else {
		r.Data["ok"] = true
	}
	payload, err := json.Marshal(r.Data)
	if err != nil {
		return `{"ok":false,"error":"encode tool result"}`
	}
	return string(payload)
}

// tool is one callable function. exec receives raw JSON arguments and returns
// a result object. It never returns a Go error: failures are results so the
// model can adapt.
type tool struct {
	schema model.ToolSchema
	exec   func(ctx context.Context, raw json.RawMessage) toolResult
	reads  bool // an MCP server says that the tool only reads
}

// toolRegistry dispatches JSON tool calls by name.
type toolRegistry struct {
	tools map[string]tool
	order []string
	// schemaLen caches each registered schema's JSON-encoded byte size, so
	// context accounting never re-marshals tools per turn.
	schemaLen map[string]int
	// onDemand are the tools behind mcp (PRD-068), nil without any.
	onDemand *onDemandTools
	// resources read a resource of an MCP server, by the name rules see;
	// resourceOf are those servers.
	resources  map[string]tool
	resourceOf []*mcp.Live
}

func newToolRegistry() *toolRegistry {
	return &toolRegistry{tools: make(map[string]tool), schemaLen: make(map[string]int)}
}

func (r *toolRegistry) register(t tool) {
	if _, exists := r.tools[t.schema.Name]; !exists {
		r.order = append(r.order, t.schema.Name)
	}
	r.tools[t.schema.Name] = t
	if b, err := json.Marshal(t.schema); err == nil {
		r.schemaLen[t.schema.Name] = len(b)
	} else {
		delete(r.schemaLen, t.schema.Name)
	}
}

// pin moves name to the front of the schema order, so a small model sees the
// guided finish tool before more open-ended ones.
func (r *toolRegistry) pin(name string) {
	if !r.has(name) {
		return
	}
	out := []string{name}
	for _, n := range r.order {
		if n != name {
			out = append(out, n)
		}
	}
	r.order = out
}

// has reports whether name is registered.
// remove drops a tool, so the model never sees it.
//
//go:noinline
func (r *toolRegistry) remove(name string) {
	delete(r.tools, name)
	delete(r.schemaLen, name)
	for i, n := range r.order {
		if n == name {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
}

//go:noinline
func (r *toolRegistry) has(name string) bool {
	_, ok := r.tools[name]
	return ok
}

// schemas returns tool schemas in registration order.
// schemaBytes returns the total JSON-encoded bytes of built-in and MCP tool
// schemas (mcp and names beginning "mcp__"), cached from registration.
func (r *toolRegistry) schemaBytes() (tools, mcpTools int) {
	for _, name := range r.order {
		if _, ok := r.tools[name]; !ok {
			continue
		}
		n := r.schemaLen[name]
		if name == mcpToolName || strings.HasPrefix(name, "mcp__") {
			mcpTools += n
		} else {
			tools += n
		}
	}
	return tools, mcpTools
}

func (r *toolRegistry) schemas() []model.ToolSchema {
	out := make([]model.ToolSchema, 0, len(r.order))
	for _, name := range r.order {
		if t, ok := r.tools[name]; ok {
			out = append(out, t.schema)
		}
	}
	return out
}

// dispatch executes a tool call. Unknown tools and malformed arguments become
// error results; only a cancelled context short-circuits as an error. cutOff
// says the output limit ended the reply the call is from: arguments that are
// not whole are then named as cut off, and none at all is not "no arguments".
func (r *toolRegistry) dispatch(ctx context.Context, call model.ToolCall, cutOff bool) toolResult {
	t, ok := r.tools[call.Name]
	if !ok {
		t, ok = r.deferred(call.Name)
	}
	if !ok {
		names := make([]string, 0, len(r.order))
		names = append(names, r.order...)
		sort.Strings(names)
		return errorResult("unknown tool %q (available: %s)", call.Name, strings.Join(names, ", "))
	}
	raw := json.RawMessage(strings.TrimSpace(call.Arguments))
	if len(raw) == 0 && !cutOff {
		raw = json.RawMessage("{}")
	}
	if !model.IsObject(string(raw)) {
		switch {
		case cutOff:
			return errorResult("the arguments for %s were cut off by the output limit; the call did not run", call.Name)
		case json.Valid(raw):
			return errorResult("arguments for %s are not a JSON object", call.Name)
		}
		return errorResult("arguments for %s are not valid JSON", call.Name)
	}
	return t.exec(context.WithValue(ctx, toolCallIDKey{}, call.ID), raw)
}

// decodeArgs decodes arguments into a typed struct, rejecting unknown fields
// so a typo surfaces as a clear result rather than silent misbehaviour.
func decodeArgs(raw json.RawMessage, dst any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errs.Errorf("invalid arguments: %w", err)
	}
	return nil
}

// The schemas of the tools are built by calls: a map written out at each place
// takes about 130 bytes of code for every entry (PRD-036).
//
//go:noinline
func stringSchema(desc string) map[string]any { return typeSchema("string", desc) }

//go:noinline
func typeSchema(kind, desc string) map[string]any {
	return map[string]any{"type": kind, "description": desc}
}

//go:noinline
func enumSchema(desc string, of ...string) map[string]any {
	return map[string]any{"type": "string", "enum": of, "description": desc}
}

// objectSchema is an object with these properties, of which required must be
// there.
//
//go:noinline
func objectSchema(properties map[string]any, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": properties}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

// builtinNames are names a turn tool may never take, whether or not the
// run offers that built-in.
var builtinNames = map[string]bool{
	"bash": true, "read": true, viewImageName: true, "write": true, "edit": true, "transcript": true, "todo_write": true,
	"auto_memory": true, "task": true, "send_message": true, "spawn_session": true, "session_status": true,
	"exit_plan_mode": true, "enter_plan_mode": true, "enter_worktree": true, "exit_worktree": true, "web_fetch": true, "web_search": true, "shell_output": true, "kill_shell": true,
	"ask_user_question": true, "skill": true, "finish": true, structuredToolName: true,
	mcpToolName: true, resourcesName: true, lspToolName: true,
	"task_create": true, workflowToolName: true, "task_get": true, "task_list": true, "task_update": true, "reminder": true,
}

// buildTools registers the standard tool set for a run.
func (e *EngineImpl) buildTools(cfg *Config, ws *Workspace, tr *Transcript) *toolRegistry {
	r := newToolRegistry()
	r.register(e.bashTool(cfg, ws))
	if e.fileTools || cfg.Restricted { // off by default: the agent works on files with bash
		r.register(e.readTool(cfg, ws))
		r.register(e.writeTool(cfg, ws))
		r.register(e.editTool(cfg, ws))
	} else {
		r.register(e.imageTool(cfg, ws))
	}
	if cfg.Languages != nil && len(cfg.Languages.Servers) > 0 {
		r.register(e.lspTool(cfg, ws))
	}
	r.register(e.transcriptTool(cfg, tr))
	r.register(e.todoTool(cfg, ws))
	if cfg.Team != nil {
		e.registerTeam(r, cfg, ws)
	}
	if cfg.Remind != nil {
		r.register(e.reminderTool(cfg, ws))
	}
	if cfg.AutoMemory != nil {
		r.register(e.autoMemoryTool(cfg))
	}
	if e.delegator != nil {
		r.register(e.taskTool(cfg))
	}
	if e.offersWorkflows(cfg) {
		r.register(e.workflowTool(cfg, ws))
	}
	if cfg.Messenger != nil {
		r.register(sendMessageTool(cfg))
	}
	if cfg.Spawner != nil && !envvar.Truthy("ONLYBASH_DISABLE_SPAWN_SESSIONS") {
		r.register(e.spawnSessionTool(cfg))
		r.register(sessionStatusTool(cfg))
	}
	if cfg.Ask != nil && cfg.ModeCeiling == "" {
		// Under a mode ceiling, leaving plan mode is not the model's call.
		r.register(e.exitPlanModeTool(cfg))
		if !isSubagent(cfg) || cfg.Fork != nil { // a copy has its conversation's tools, for the cache
			r.register(e.enterPlanModeTool(cfg))
		}
	}
	if cfg.Worktrees != nil && (!isSubagent(cfg) || cfg.Fork != nil) {
		enter, exit := e.worktreeTools(cfg, ws)
		r.register(enter)
		r.register(exit)
	}
	if !cfg.NoWeb {
		// ONLYBASH_DISABLE_WEB_FETCH is Claude Code's
		// CLAUDE_CODE_DISABLE_WEB_FETCH.
		if !envvar.Truthy("ONLYBASH_DISABLE_WEB_FETCH") {
			r.register(e.webFetchTool(cfg))
		}
		r.register(e.webSearchTool(cfg))
	}
	if cfg.Shells != nil {
		r.register(e.shellOutputTool(cfg))
		r.register(killShellTool(cfg))
	}
	if cfg.Ask != nil {
		r.register(e.askTool(cfg))
	}
	if t, ok := e.skillTool(cfg, ws, r); ok {
		r.register(t)
	}
	cfg.ExternalTools = agentExternalTools(cfg)
	e.deferMCP(cfg, tr)
	for _, x := range cfg.ExternalTools {
		if !x.OnDemand && !r.has(x.Schema.Name) { // built-ins keep their names
			r.register(e.externalTool(cfg, ws, x))
		}
	}
	e.registerMCP(r, cfg, ws)
	e.registerResources(r, cfg)
	if schema := taskSchema(cfg); schema != nil {
		r.register(structuredOutputTool(schema))
		r.pin(structuredToolName)
	}
	if modeOf(cfg) == core.ModeGuided {
		r.register(e.finishTool())
		r.pin("finish")
	}
	// A deny rule naming a whole tool (Claude Code's --disallowedTools
	// WebSearch, or permissions.deny ["WebSearch"]), or a glob, takes the tool away
	// instead of refusing every call to it.
	for _, name := range append([]string(nil), r.order...) {
		if cfg.Rules.removes(name) != "" {
			r.remove(name)
		}
	}
	// --disable-slash-commands also turns skills off.
	if cfg.Task != nil && cfg.Task.Metadata["disable_skills"] == "true" {
		r.remove("skill")
	}
	// Claude Code's --tools: only the named built-in tools are offered.
	if cfg.Task != nil {
		if spec, ok := cfg.Task.Metadata["tools"]; ok {
			keepTools(r, spec)
		}
	}
	if cfg.Restricted {
		restrictTools(r, cfg.Task.Metadata["tools"])
	}
	keepAgentTools(r, cfg)
	if len(cfg.TurnTools) > 0 {
		e.registerTurnTools(r, cfg, ws, builtinNames)
	}
	return r
}

// keepTools applies a --tools list: "none" offers no built-in tool,
// otherwise only tools named (Claude Code or OnlyBash names, comma or space
// separated) stay. MCP tools and the tools that end a run always stay.
func keepTools(r *toolRegistry, spec string) {
	var names []string
	if spec != "none" {
		names = strings.FieldsFunc(spec, func(c rune) bool { return c == ',' || c == ' ' || c == '\n' })
	}
	for _, tool := range append([]string(nil), r.order...) {
		if tool == "finish" || tool == structuredToolName || tool == mcpToolName || tool == resourcesName || strings.HasPrefix(tool, "mcp__") {
			continue
		}
		if !namesTool(names, tool) {
			r.remove(tool)
		}
	}
}

// CommonTools is a --tools list with the built-in tools that both lists name.
func CommonTools(a, b string) string {
	var both []string
	for tool := range builtinNames {
		if a != "none" && b != "none" && NamesTool(a, tool) && NamesTool(b, tool) {
			both = append(both, tool)
		}
	}
	if len(both) == 0 {
		return "none"
	}
	slices.Sort(both)
	return strings.Join(both, ",")
}

func namesTool(names []string, tool string) bool {
	return slices.ContainsFunc(names, func(n string) bool {
		return ruleCovers(n, tool) || n == tool || slices.Contains(hooks.ToolNames(tool), n)
	})
}

func modeOf(cfg *Config) core.AutonomyMode {
	m := cfg.Execution.Mode
	if !m.Valid() {
		return core.ModeAdaptive
	}
	return m
}

// toolOutputBudget is the effective per-result cap: the run execution config
// wins when set, otherwise the engine option.
//
//go:noinline
func (e *EngineImpl) toolOutputBudget(cfg *Config) int {
	if cfg.Execution.MaxToolOutput > 0 {
		return cfg.Execution.MaxToolOutput
	}
	return e.maxToolOutput
}

// bashOutputBudget is toolOutputBudget for commands: bashOutputMaxChars goes
// before it.
//
//go:noinline
func (e *EngineImpl) bashOutputBudget(cfg *Config) int {
	if cfg.BashOutput > 0 {
		return cfg.BashOutput
	}
	return e.toolOutputBudget(cfg)
}

// defaultTimeout is the effective bash timeout.
func defaultTimeout(cfg *Config) time.Duration {
	if d, ok := envvar.Millis("BASH_DEFAULT_TIMEOUT_MS"); ok && d > 0 {
		return d // Claude Code's variable
	}
	if cfg.DefaultTimeout > 0 {
		return cfg.DefaultTimeout
	}
	return 120 * time.Second
}

// truncateOutput caps s at max bytes with a marker that states how many bytes
// were omitted and suggests redirecting output to a file.
//
//go:noinline
func truncateOutput(s string, max int, stream string) (string, int) {
	return truncateOutputAt(s, max, stream, "")
}

// truncateOutputAt keeps the beginning and, larger, the end of output that is
// over max bytes (PRD-046): compilers and test runners print their summary
// and decisive error last. Cuts fall on line boundaries when one is near and
// never split a UTF-8 sequence. path, when set, holds the complete output.
func truncateOutputAt(s string, max int, stream, path string) (string, int) {
	if max <= 0 || len(s) <= max {
		return s, 0
	}
	headN := max * 2 / 5
	tailN := max - headN
	head := truncateBytes(s, headN)
	if i := strings.LastIndexByte(head, '\n'); i >= 0 && len(head)-i <= 512 {
		head = head[:i+1]
	}
	start := len(s) - tailN
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	if i := strings.IndexByte(s[start:], '\n'); i >= 0 && i < 512 && start+i+1 < len(s) {
		start += i + 1
	}
	tail := s[start:]
	omitted := len(s) - len(head) - len(tail)
	where := "write output to a file (e.g. command > out.txt) and read it with offset/limit to see the rest"
	if path != "" {
		where = "the complete output is in " + path + "; read it with offset/limit or search it"
	}
	hint := fmt.Sprintf("\n... [%s truncated: %d of %d bytes omitted from the middle; %s] ...\n", stream, omitted, len(s), where)
	return head + hint + tail, omitted
}

// requiresApproval decides whether an action needs human authorisation given
// the policy. It matches the documented sensitive set: destructive shell
// commands, writes outside the workspace and network use when disabled.
func requiresApproval(policy string, sensitive bool) bool {
	switch policy {
	case core.ApprovalAlways:
		return true
	case core.ApprovalNever:
		return false
	default:
		return sensitive
	}
}

var destructivePatterns = []string{
	"rm -rf", "rm -fr", "rm --recursive", "mkfs", "dd if=", "dd of=",
	":(){", "chmod -r 777 /", "chown -r", "> /dev/sd",
}

// destructiveWord are programs that no command may start by itself. As a part
// of another word they mean nothing: Haushalt, pseudo, srv.Shutdown(ctx).
// destructiveStart is for the text of a here-document or a commit message, which
// is source code or prose: there they count where a command can start, not in "graceful shutdown".
var (
	destructiveWord  = lazyregexp.New(`(?i)(?:^|[^\pL\d_.-])(?:(?:vi|g|gk|kde)?sudo(?:edit|-rs)?|doas|shutdown|reboot|halt)(?:$|[^\pL\d_(-])`)
	destructiveStart = lazyregexp.New("(?i)(?:^|[\n;&|(\"'`{!]|\\b(?:then|do|else|exec|nohup|env|xargs|command|nice|time|timeout)(?:[ \t]+[-\\d]\\S*)*[ \t])[ \t]*(?:/[^\\s]*/)?(?:(?:vi|g|gk|kde)?sudo(?:edit|-rs)?|doas|shutdown|reboot|halt)(?:$|[\\s;&|)\"'`])")
)

// startsDestructive reports whether a line names a program that no
// command may start by itself.
func startsDestructive(cmd string) bool {
	r := newCommandReader(cmd)
	texts := r.texts
	for i := range r.cmds {
		words := r.cmds[i].words
		for j := range words {
			w := &words[j]
			if j == 0 && (strings.Contains(w.text, "/") || w.open) || runsText[w.text[strings.LastIndex(w.text, "/")+1:]] {
				r.odd = true // what is written here may run as commands
			}
			if j > 0 && (words[0].text == "git" || words[0].text == "gh") && w.quoted && !w.open && takesMessage[words[j-1].text] {
				texts = append(texts, &w.text)
			}
		}
	}
	if r.odd {
		texts = nil
	}
	for _, text := range texts {
		if text == nil || *text == "" {
			continue
		}
		if destructiveStart.MatchString(*text) {
			return true
		}
		cmd = strings.Replace(cmd, *text, "", 1)
	}
	return destructiveWord.MatchString(cmd)
}

// runsText are programs that take commands from their input, an argument or a
// file; takesMessage are the options of git and gh with prose after them.
var (
	runsText = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "fish": true, "busybox": true,
		"ssh": true, "source": true, ".": true, "eval": true, "parallel": true, "at": true, "batch": true, "crontab": true, "make": true}
	takesMessage = map[string]bool{"-m": true, "-am": true, "--message": true, "--body": true, "--title": true, "-b": true, "-t": true}
)

// capToolPayload keeps a tool result valid JSON. Tools truncate their own
// content fields; this is a last-resort guard for pathological escaping, where
// the encoded object grew past the budget. It replaces the payload with a
// small JSON notice plus a preview instead of cutting JSON mid-object.
func capToolPayload(payload string, max int) string {
	if max <= 0 || len(payload) <= max {
		return payload
	}
	preview, _ := truncateOutput(payload, max/2, "tool result")
	notice := map[string]any{
		"ok":            false,
		"error":         "tool result exceeded the output cap",
		"truncated":     true,
		"bytes_omitted": len(payload) - len(preview),
		"preview":       preview,
	}
	encoded, err := json.Marshal(notice)
	if err != nil {
		return `{"ok":false,"error":"tool result exceeded the output cap"}`
	}
	return string(encoded)
}

// networkAllowed is the network value in effect for a run's commands: the
// agent's flag or the server's setting. A run without an agent is the
// caller's own and is not restricted.
func networkAllowed(cfg *Config) bool {
	return cfg.Agent == nil || !cfg.NetworkOff && (cfg.Agent.Sandbox.Network || cfg.Network)
}

// commandSensitive reports whether a shell command matches the sensitive
// policy: destructive commands, writes to files outside the workspace or to
// protected ones, or network use when network is disabled.
func commandSensitive(cfg *Config, cmd string, networkAllowed bool, workspace string) bool {
	if commandDangerous(cmd, workspace) || workspace != "" && writesElsewhere(cfg, cmd, workspace) != nil {
		return true
	}
	return !networkAllowed && namesNetwork(cmd)
}

// namesNetwork reports whether a line names a program for the network.
func namesNetwork(cmd string) bool {
	lower := strings.ToLower(cmd)
	return slices.ContainsFunc([]string{"curl ", "wget ", "nc ", "ncat ", "ssh ", "scp ", "git clone", "pip install", "npm install", "go get "}, func(p string) bool {
		return strings.Contains(lower, p)
	})
}

// commandDangerous is the part of commandSensitive no sandbox stands in for:
// destructive commands, and changes to what is the person's to change.
func commandDangerous(cmd, root string) bool {
	lower := strings.ToLower(cmd)
	for _, p := range destructivePatterns {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return startsDestructive(cmd) || goalCheckChange.MatchString(cmd) || touchesApprovals(cmd, root) && !readOnlyCommand(cmd, root)
}

// gate consults the approval gate. A nil gate allows everything; a nil error
// allows, any error denies with its message preserved.
func (e *EngineImpl) gate(ctx context.Context, cfg *Config, action, detail string) error {
	if cfg.Approvals == nil {
		return nil
	}
	err := cfg.Approvals(ctx, cfg.Task, action, detail)
	if err != nil {
		return errs.Errorf("%w: %w", ErrApprovalDenied, err)
	}
	return nil
}

// resolveWorkspacePath confines a model-supplied path to the workspace. The
// executor's own resolver (sandbox.ResolvePath, once the executor branch is
// merged into this branch) is the authoritative check; meanwhile the workspace
// resolver applies the same contract: absolute paths, ".." escapes and
// symlinked parents are rejected before any I/O happens.
func resolveWorkspacePath(ws *Workspace, cfg *Config, rel string) (string, error) {
	if ws == nil {
		return "", errors.New("workspace is not configured")
	}
	abs, err := ws.Resolve(rel)
	if err == nil || !filepath.IsAbs(rel) {
		return abs, err
	}
	// permissions.additionalDirectories: more folders the file tools may use.
	for _, dir := range cfg.ExtraDirs {
		if r, rerr := filepath.Rel(dir, rel); rerr == nil && within(dir, rel) {
			if p, perr := resolveInside(dir, r); perr == nil {
				return p, nil
			}
		}
	}
	return abs, err
}
