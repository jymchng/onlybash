package hooks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/shell"
)

// Events a hook can be attached to.
const (
	UserPromptSubmit   = "UserPromptSubmit"
	PreToolUse         = "PreToolUse"
	PermissionRequest  = "PermissionRequest"
	PostToolUse        = "PostToolUse"
	PostToolUseFailure = "PostToolUseFailure"
	Stop               = "Stop"
	StopFailure        = "StopFailure"
	SubagentStop       = "SubagentStop"
	SessionStart       = "SessionStart"
	SessionEnd         = "SessionEnd"
	PreCompact         = "PreCompact"
	Notification       = "Notification"

	SubagentStart       = "SubagentStart"
	PostCompact         = "PostCompact"
	PermissionDenied    = "PermissionDenied"
	InstructionsLoaded  = "InstructionsLoaded"
	UserPromptExpansion = "UserPromptExpansion"
	Setup               = "Setup"

	PostToolBatch   = "PostToolBatch"
	Interrupt       = "Interrupt"
	PreModelSwitch  = "PreModelSwitch"
	PostModelSwitch = "PostModelSwitch"
	TaskCreated     = "TaskCreated"
	TaskCompleted   = "TaskCompleted"
	FileChanged     = "FileChanged"
	ConfigChange    = "ConfigChange"
	WorktreeCreate  = "WorktreeCreate"
	WorktreeRemove  = "WorktreeRemove"
	// CwdChanged is about /cd: every command starts in the project's folder.
	CwdChanged = "CwdChanged"
	// PreSkillShellCommand is about a command that runs while a skill loads.
	PreSkillShellCommand = "PreSkillShellCommand"

	TeammateIdle = "TeammateIdle"
	// DirectoryAdded is about /add-dir.
	DirectoryAdded = "DirectoryAdded"
	// Elicitation can answer the question of an MCP server, and
	// ElicitationResult change the person's answer.
	Elicitation       = "Elicitation"
	ElicitationResult = "ElicitationResult"
	// MessageDisplay can change how an answer looks on the screen.
	MessageDisplay = "MessageDisplay"
)

var supportedEvents = map[string]bool{
	UserPromptSubmit: true, PreToolUse: true, PermissionRequest: true, PostToolUse: true,
	PostToolUseFailure: true, Stop: true, SubagentStop: true,
	SessionStart: true, SessionEnd: true, PreCompact: true, Notification: true, StopFailure: true,
	SubagentStart: true, PostCompact: true, PermissionDenied: true, InstructionsLoaded: true, UserPromptExpansion: true,
	PostToolBatch: true, Interrupt: true, PreModelSwitch: true, PostModelSwitch: true, TaskCreated: true, TaskCompleted: true,
	FileChanged: true, ConfigChange: true, WorktreeCreate: true, WorktreeRemove: true,
	Setup: true, CwdChanged: true, PreSkillShellCommand: true,
	TeammateIdle: true, DirectoryAdded: true, Elicitation: true, ElicitationResult: true, MessageDisplay: true,
}

const powerShell = "powershell" // Handler.Shell

// version tells the hooks an older OnlyBash did not run from those it did: an
// approval from then does not cover them. plugins.HookVersion is the newest.
func (h Handler) version() int {
	if h.Type == typeAgent {
		return 19
	}
	v := eventVersion(h.Event)
	if v > 14 {
		return v
	}
	if h.OnFailure == "continue" {
		return 13
	}
	if h.Type == typeMCP || h.Type == typePrompt || h.AsyncRewake {
		return 12
	}
	if h.Shell != "" {
		v = max(v, 9)
	}
	if h.Type == typeHTTP || h.Async {
		v = max(v, 4)
	}
	if h.usesOption() {
		v = max(v, 11)
	}
	return v
}

// newKind names what version is about.
func (h Handler) newKind() string {
	switch {
	case h.Type == typeAgent:
		return h.Type
	case eventVersion(h.Event) > 14:
		return h.Event
	case h.OnFailure == "continue":
		return "\"onFailure\": \"continue\""
	case h.Type == typeMCP || h.Type == typePrompt:
		return h.Type
	case h.AsyncRewake:
		return "asyncRewake"
	case h.usesOption():
		return "plugin option"
	case h.Shell != "" && eventVersion(h.Event) < 9:
		return "PowerShell"
	case eventVersion(h.Event) > 4:
		return h.Event
	case h.Type == typeHTTP:
		return "http"
	case h.Async:
		return "async"
	}
	return h.Event
}

// eventVersion tells the events OnlyBash learned later from the first ones
// (contentHash): an older approval does not cover them.
func eventVersion(event string) int {
	switch {
	case event == MessageDisplay:
		return 18
	case event == TeammateIdle || event == DirectoryAdded || eliciting(event):
		return 16
	case event == PreSkillShellCommand:
		return 15
	case event == CwdChanged:
		return 14
	case event == WorktreeRemove:
		return 10
	case event == FileChanged || event == ConfigChange || event == WorktreeCreate:
		return 8
	case event == Setup:
		return 7
	case event == PostToolBatch || event == Interrupt || event == PreModelSwitch || event == PostModelSwitch || event == TaskCreated || event == TaskCompleted:
		return 6
	case event == SubagentStart || event == PostCompact || event == PermissionDenied || event == InstructionsLoaded || event == UserPromptExpansion:
		return 5
	case event == StopFailure:
		return 3
	case sessionEvent(event):
		return 2
	}
	return 1
}

// sessionEvent reports whether the event is about the session itself, or how
// a turn failed. Its matcher is tested against Request.Kind, and only
// PreCompact can stop anything.
func sessionEvent(event string) bool {
	switch event {
	case SessionStart, SessionEnd, PreCompact, Notification, StopFailure, SubagentStart, PostCompact, InstructionsLoaded, Interrupt, PostModelSwitch, Setup, FileChanged, DirectoryAdded:
		return true
	}
	return false
}

// kindEvent reports whether the matcher is tested against Request.Kind.
func kindEvent(event string) bool {
	return sessionEvent(event) || event == SubagentStop || event == UserPromptExpansion || event == PreModelSwitch || event == ConfigChange || eliciting(event)
}

func eliciting(event string) bool { return event == Elicitation || event == ElicitationResult }

func toolEvent(event string) bool {
	switch event {
	case PreToolUse, PermissionRequest, PostToolUse, PostToolUseFailure, PermissionDenied, PreSkillShellCommand:
		return true
	}
	return false
}

// blockingEvent reports whether onFailure applies to the event.
func blockingEvent(event string) bool {
	switch event {
	case PreToolUse, PermissionRequest, UserPromptSubmit, PreCompact, UserPromptExpansion, PreModelSwitch, PostToolBatch, TaskCreated, PreSkillShellCommand, Elicitation, ElicitationResult:
		return true
	}
	return false
}

// Handler states: "" is one that can run.
const (
	StateInvalid     = "invalid"
	StateUnsupported = "unsupported"
	// StateUnapproved is a hook in a file approved when OnlyBash did not run
	// its event yet, and said so.
	StateUnapproved = "not approved"
)

// Handler is one hook of a settings file's hooks.
type Handler struct {
	Event   string   `json:"event"`
	Matcher string   `json:"matcher,omitempty"`
	Type    string   `json:"type,omitempty"`
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	If      string   `json:"if,omitempty"`
	// Shell is "powershell" for a command that PowerShell reads.
	Shell string `json:"shell,omitempty"`
	// TimeoutSec is the time limit in seconds (0: the event's default).
	TimeoutSec float64 `json:"timeout,omitempty"`
	OnFailure  string  `json:"on_failure,omitempty"`
	// Async starts a command and does not wait for it.
	Async bool `json:"async,omitempty"`
	// AsyncRewake tells the agent what an async command printed when it ends
	// with exit code 2, and wakes it.
	AsyncRewake bool `json:"async_rewake,omitempty"`
	// Server, Tool and Input are an mcp_tool hook's call.
	Server string          `json:"server,omitempty"`
	Tool   string          `json:"tool,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
	// Prompt is what a prompt hook asks Model, "" for the conversation's. A no
	// ends the turn on some events, unless ContinueOnBlock tells the agent.
	Prompt          string `json:"prompt,omitempty"`
	Model           string `json:"model,omitempty"`
	ContinueOnBlock bool   `json:"continue_on_block,omitempty"`
	// Once ends a skill's hook after its first run that succeeds.
	Once bool `json:"once,omitempty"`
	// URL is where an http hook sends its input, EnvVars what its headers may
	// hold of the environment. The headers' values are not listed.
	URL         string   `json:"url,omitempty"`
	HeaderNames []string `json:"header_names,omitempty"`
	EnvVars     []string `json:"allowed_env_vars,omitempty"`
	// State is "" (can run), "invalid" or "unsupported"; Problem says why.
	State   string `json:"state,omitempty"`
	Problem string `json:"problem,omitempty"`

	headers map[string]string
	hasArgs bool
	match   func(name string) bool
}

// Line is the command as a person reads it, arguments included.
func (h Handler) Line() string {
	switch h.Type {
	case typeHTTP:
		return "POST " + h.URL
	case typeMCP, typePrompt, typeAgent:
		return h.name()
	}
	line := h.Command
	for _, a := range h.Args {
		line += " " + shellQuote(a)
	}
	return line
}

// sessionEndTimeout is Claude Code's limit for SessionEnd hooks without a
// timeout of their own; set tells whether the person chose it.
func sessionEndTimeout() (d time.Duration, set bool) {
	if n, ok := envvar.Int("ONLYBASH_SESSIONEND_HOOKS_TIMEOUT_MS"); ok && n > 0 {
		return time.Duration(n) * time.Millisecond, true
	}
	return 1500 * time.Millisecond, false
}

// sessionEndMax caps the time SessionEnd hooks can ask for in a settings file.
const sessionEndMax = 60 * time.Second

func (h Handler) timeout() time.Duration {
	if h.TimeoutSec > 0 {
		return time.Duration(h.TimeoutSec * float64(time.Second))
	}
	if h.Async {
		return 600 * time.Second
	}
	if h.Type == typePrompt {
		return 30 * time.Second
	}
	if h.Type == typeAgent {
		return 60 * time.Second
	}
	if h.Event == MessageDisplay { // the person waits for the text
		return 10 * time.Second
	}
	if h.Event == UserPromptSubmit || h.Event == PreModelSwitch || h.Event == Interrupt {
		return 30 * time.Second
	}
	if h.Event == SessionEnd {
		d, _ := sessionEndTimeout()
		return d
	}
	return 600 * time.Second
}

// failsClosed reports whether a failure of this handler refuses the action.
func (h Handler) failsClosed() bool {
	if h.Event == PreSkillShellCommand && h.judged() {
		return true // as documented: a guard that cannot run
	}
	return h.Event == WorktreeCreate || h.Event == WorktreeRemove || h.OnFailure == "block" && blockingEvent(h.Event) && !h.Async && !h.judged()
}

// canonical re-encodes JSON compactly with sorted keys, the form that is
// hashed and the form that is parsed, so what runs is what was hashed.
func canonical(raw json.RawMessage) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}

// parse reads a hooks value in canonical form. Everything it cannot use
// becomes a Handler with a State and a Problem, so it is listed, never lost.
func parse(doc []byte) []Handler {
	var events map[string]json.RawMessage
	if err := json.Unmarshal(doc, &events); err != nil {
		return []Handler{{State: StateInvalid, Problem: "hooks must be an object of event names"}}
	}
	names := make([]string, 0, len(events))
	for n := range events {
		names = append(names, n)
	}
	slices.Sort(names)
	var out []Handler
	for _, event := range names {
		bad := func(format string, args ...any) {
			out = append(out, Handler{Event: event, State: StateInvalid, Problem: fmt.Sprintf(format, args...)})
		}
		var groups []json.RawMessage
		if err := json.Unmarshal(events[event], &groups); err != nil {
			bad("%s must be a list", event)
			continue
		}
		for _, g := range groups {
			var fields map[string]json.RawMessage
			var group struct {
				matcher string
				hooks   []json.RawMessage
			}
			if err := json.Unmarshal(g, &fields); err != nil || fields == nil {
				bad("each entry of %s must be an object with \"matcher\" and \"hooks\"", event)
				continue
			}
			var matcherErr error
			if m, ok := fields["matcher"]; ok && string(m) != "null" {
				if err := json.Unmarshal(m, &group.matcher); err != nil {
					matcherErr = errs.Errorf("matcher must be text")
				}
			}
			if err := json.Unmarshal(fields["hooks"], &group.hooks); err != nil {
				bad("an entry of %s has no \"hooks\" list", event)
				continue
			}
			for _, raw := range group.hooks {
				out = append(out, parseHandler(event, group.matcher, matcherErr, raw))
			}
		}
	}
	return out
}

func parseHandler(event, matcher string, matcherErr error, raw json.RawMessage) Handler {
	h := Handler{Event: event, Matcher: matcher}
	set := func(state, format string, args ...any) {
		if h.State == "" {
			h.State, h.Problem = state, fmt.Sprintf(format, args...)
		}
	}
	var f map[string]json.RawMessage
	if err := json.Unmarshal(raw, &f); err != nil || f == nil {
		set(StateInvalid, "a hook must be an object")
		return h
	}
	field := func(key string, dst any, want string) {
		if v, ok := f[key]; ok && string(v) != "null" {
			if err := json.Unmarshal(v, dst); err != nil {
				set(StateInvalid, "%s must be %s", key, want)
			}
		}
	}
	var sh string
	field("type", &h.Type, "text")
	field("command", &h.Command, "text")
	field("args", &h.Args, "a list of text")
	field("if", &h.If, "text")
	field("timeout", &h.TimeoutSec, "a number of seconds")
	field("onFailure", &h.OnFailure, "text")
	field("async", &h.Async, "true or false")
	field("once", &h.Once, "true or false")
	field("asyncRewake", &h.AsyncRewake, "true or false")
	h.Async = h.Async || h.AsyncRewake
	field("shell", &sh, "text")
	if h.Type == typeHTTP {
		h.Command, h.Args = "", nil
		field("url", &h.URL, "text")
		field("headers", &h.headers, "an object of text")
		field("allowedEnvVars", &h.EnvVars, "a list of text")
		h.HeaderNames = slices.Sorted(maps.Keys(h.headers))
	}
	if h.Type == typeMCP || h.judged() {
		h.Command, h.Args = "", nil
		field("server", &h.Server, "text")
		field("tool", &h.Tool, "text")
		field("prompt", &h.Prompt, "text")
		field("model", &h.Model, "text")
		if h.Type != typeAgent {
			field("continueOnBlock", &h.ContinueOnBlock, "true or false")
		}
		if in := f["input"]; len(in) > 0 && string(in) != "null" {
			h.Input = in
		}
	}
	h.hasArgs = h.Args != nil
	if sh == powerShell && h.Type == "command" && !h.hasArgs { // with args, no shell reads them
		h.Shell = sh
	}

	switch {
	case (event == WorktreeCreate || event == WorktreeRemove) && h.Async:
		set(StateInvalid, "OnlyBash waits for a %s hook, so it cannot be async", event)
	case !supportedEvents[event]:
		set(StateUnsupported, "OnlyBash has no %s event", event)
	case event == PreSkillShellCommand && h.judged():
		set(StateInvalid, "%s takes no %q hooks, so the commands it is for do not run", event, h.Type)
	case h.Type != "" && h.Type != "command" && h.Type != typeHTTP && h.Type != typeMCP && !h.judged():
		set(StateUnsupported, "OnlyBash knows no hook of the type %q", h.Type)
	case event == Setup && h.Type != "" && h.Type != "command":
		set(StateUnsupported, "Setup runs only \"command\" hooks")
	case h.Type == typeMCP && !mcpEvent(event):
		set(StateUnsupported, "no MCP server is at hand when %s happens", event)
	case h.Type == typePrompt && !promptEvent(event):
		set(StateUnsupported, "%s takes no \"prompt\" hooks", event)
	case h.Type == typeAgent && !agentEvent(event):
		set(StateUnsupported, "%s takes no \"agent\" hooks", event)
	case h.Async && h.Type != "" && h.Type != "command":
		set(StateUnsupported, "async is for \"command\" hooks")
	case h.Shell != "" && shell.PowerShell() == "":
		set(StateUnsupported, "PowerShell is not installed: it needs pwsh on the PATH")
	case sh != "" && sh != "bash" && sh != powerShell:
		set(StateUnsupported, "shell %q is not available", sh)
	case h.hasArgs && h.Type == "command" && !shell.IsPosix(shell.Path()):
		set(StateUnsupported, "args needs the bash of Git for Windows, which is not installed")
	}
	if h.Type == "" {
		set(StateInvalid, "type is missing (use \"command\")")
	}
	switch {
	case h.Type == typeHTTP:
		if err := checkURL(h.URL); err != nil {
			set(StateInvalid, "%v", err)
		}
	case h.Type == typeMCP:
		if _, ok := object(h.Input); h.Input != nil && !ok {
			set(StateInvalid, "input must be an object")
		}
		if h.Server == "" || h.Tool == "" {
			set(StateInvalid, "an \"mcp_tool\" hook needs server and tool")
		}
	case h.judged():
		if strings.TrimSpace(h.Prompt) == "" {
			set(StateInvalid, "prompt is missing")
		}
	case strings.TrimSpace(h.Command) == "":
		set(StateInvalid, "command is missing")
	}
	if strings.ContainsRune(h.Command, 0) || slices.ContainsFunc(h.Args, func(a string) bool { return strings.ContainsRune(a, 0) }) {
		set(StateInvalid, "command holds a NUL character")
	}
	if h.TimeoutSec < 0 || math.IsNaN(h.TimeoutSec) || h.TimeoutSec > 86400 {
		set(StateInvalid, "timeout must be between 0 and 86400 seconds")
	}
	if h.OnFailure != "" && h.OnFailure != "block" && h.OnFailure != "continue" {
		set(StateInvalid, "onFailure %q is not valid (want \"block\" or \"continue\")", h.OnFailure)
		h.OnFailure = "block" // someone who writes onFailure wants a guard
	}
	if h.If != "" {
		if !toolEvent(event) {
			set(StateInvalid, "if applies to tool events only")
		} else if !validRule(h.If) {
			set(StateInvalid, "if %q is not a permission rule such as Bash(git push *)", h.If)
		}
	}
	if matcherErr != nil {
		set(StateInvalid, "%v", matcherErr)
	}
	if toolEvent(event) || kindEvent(event) {
		m, err := compileMatcher(event, matcher)
		if err != nil {
			set(StateInvalid, "matcher %q: %v", matcher, err)
		}
		h.match = m
	}
	return h
}

// validRule accepts "Name" and "Name(specifier)".
var ruleRE = lazyregexp.New(`(?s)^\s*[A-Za-z0-9_*-]+(\(.*\))?\s*$`)

func validRule(rule string) bool { return ruleRE.MatchString(rule) }

var exactMatcher = lazyregexp.New(`^[A-Za-z0-9_\-, |]*$`)

// compileMatcher returns the matcher's test for one tool name. Empty and *
// match all; a list of plain names matches exactly; anything else is an
// unanchored RE2 expression. For StopFailure only | divides a list, as in
// Claude Code.
func compileMatcher(event, m string) (func(string) bool, error) {
	if t := strings.TrimSpace(m); t == "" || t == "*" {
		return func(string) bool { return true }, nil
	}
	if exactMatcher.MatchString(m) && !(event == StopFailure && strings.ContainsAny(m, "-, ")) {
		names := strings.FieldsFunc(m, func(r rune) bool { return r == '|' || r == ',' })
		for i := range names {
			names[i] = strings.TrimSpace(names[i])
		}
		return func(name string) bool { return name != "" && slices.Contains(names, name) }, nil
	}
	re, err := regexp.Compile(m)
	if err != nil {
		return nil, err
	}
	return re.MatchString, nil
}

// claudeNames are Claude Code's names of OnlyBash's tools. The first is the
// one hooks are told.
var claudeNames = map[string][]string{
	"bash":              {"Bash"},
	"read":              {"Read"},
	"view_image":        {"Read"}, // a hook that guards reads guards it too
	"write":             {"Write"},
	"edit":              {"Edit"},
	"web_fetch":         {"WebFetch"},
	"web_search":        {"WebSearch"},
	"todo_write":        {"TodoWrite"},
	"task_create":       {"TaskCreate"},
	"reminder":          {"CronCreate"},
	"task_get":          {"TaskGet"},
	"task_list":         {"TaskList"},
	"task_update":       {"TaskUpdate"},
	"task":              {"Task", "Agent"},
	"skill":             {"Skill"},
	"workflow":          {"Workflow"},
	"exit_plan_mode":    {"ExitPlanMode"},
	"enter_plan_mode":   {"EnterPlanMode"},
	"enter_worktree":    {"EnterWorktree"},
	"exit_worktree":     {"ExitWorktree"},
	"ask_user_question": {"AskUserQuestion"},
	"shell_output":      {"BashOutput"},
	"kill_shell":        {"KillShell"},
	"lsp":               {"LSP"},
	"mcp_resources":     {"ListMcpResourcesTool"},
}

// ToolName is the tool's name as hooks are told it.
func ToolName(tool string) string {
	if n := ToolNames(tool); len(n) > 0 {
		return n[0]
	}
	return tool
}

// ToolNames are Claude Code's names of the tool.
func ToolNames(tool string) []string {
	if strings.HasSuffix(tool, mcp.ResourceRead) {
		return []string{"ReadMcpResourceTool"}
	}
	return claudeNames[tool]
}

func (h Handler) matchesTool(tool string) bool {
	if h.match == nil { // an invalid matcher could mean any tool
		return true
	}
	return h.match(tool) || slices.ContainsFunc(ToolNames(tool), h.match)
}

// onFiles reports whether a hook is on a file tool and not on bash.
func (h Handler) onFiles(tool string) bool {
	return h.matchesTool(tool) && !h.matchesTool("bash")
}

// ForFiles reports whether an approved hook on Edit or Write, and not on Bash,
// waits for the event.
func (r *Runner) ForFiles(event string) bool {
	for i := range r.set.Sources {
		src := &r.set.Sources[i]
		for at, h := range src.Handlers {
			if src.Status == StatusApproved && h.Event == event && h.State == "" && r.runsNow(src, at) && (h.onFiles("edit") || h.onFiles("write")) {
				return true
			}
		}
	}
	return false
}

// FileHooks says which hooks wait for Claude Code's file tools before a file
// changes: here the model changes files with bash, so they hear only of those
// that the command names.
func FileHooks(set *Set) (out []string) {
	last := ""
	for _, src := range set.Sources {
		for _, h := range src.Handlers {
			if h.match == nil || h.Event != PreToolUse || h.matchesTool("bash") || !h.match("Edit") && !h.match("Write") {
				continue
			}
			line := "The " + h.Event + " hook on " + h.Matcher + " in " + src.Path + " only sees the files that a command names: OnlyBash changes files with bash, and what a script changes is not known before. To forbid files, use a deny rule"
			if line != last {
				out = append(out, line)
			}
			last = line
		}
	}
	return out
}

// boolSetting reads a true/false setting kept as raw JSON. Any other value
// is a problem, and ok is false.
func boolSetting(raw json.RawMessage) (on, ok bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return false, true
	}
	if json.Unmarshal(raw, &on) != nil {
		return false, false
	}
	return on, true
}

// shellQuote quotes s as one POSIX shell word.
func shellQuote(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./:=@%+,", r))
	}) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
