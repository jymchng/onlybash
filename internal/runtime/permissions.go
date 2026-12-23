package runtime

// Permission modes, ported from Claude Code. Every tool that changes
// something asks permit() first; what happens depends on the session's
// mode:
//
//	mode          file edits   commands                          web, MCP
//	auto          run          risky ones refused with a reason   run
//	manual        ask          ask unless read-only               ask
//	acceptEdits   run          ask unless read-only or mkdir/…    ask
//	plan          refused      read-only only                     web runs, MCP asks
//	bypass        run          run                                run
//
// Removing the home folder, the disk or the working folder is asked in every
// mode that can ask, bypass and auto included (critical.go).
//
// "Ask" is Claude Code's permission prompt, shown through the question
// dialog: Yes / Yes, and don't ask again … / No. "Don't ask again" lasts
// for the session (for edits it switches the session to accept edits, as
// Claude Code does); "No" ends the turn so the user can say what to do
// instead. Where nobody can answer (a subagent, an API client) the
// server's approval gate decides, or the action is refused.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
)

// Modes holds each session's permission mode and the "don't ask again"
// rules granted in it. The server keeps one for all runs, so a mode the
// user changes mid-run applies at the next tool call.
type Modes struct {
	// Load reads the stored mode of a session this process has no mode of
	// yet; empty when it has none. While it fails the mode is manual. Save
	// stores a mode that changed. Both are set before the first use, or not
	// at all.
	Load func(sessionID string) (core.PermissionMode, error)
	Save func(sessionID string, m core.PermissionMode) error

	saving   sync.Mutex // one Save at a time, so the last mode is the stored one
	mu       sync.Mutex
	modes    map[string]core.PermissionMode
	rules    map[string]map[string]bool
	override map[string]bool
	auto     map[string]*autoState // what auto mode blocked (auto_blocks.go)
	held     map[string]bool       // questions whose time limit was lifted
	unsaved  map[string]bool       // Save failed: the next Set tries again
}

// NewModes returns an empty registry.
func NewModes() *Modes {
	return &Modes{modes: map[string]core.PermissionMode{}, rules: map[string]map[string]bool{}, override: map[string]bool{}, unsaved: map[string]bool{}}
}

// Get returns a session's mode, if one was set, by this process or before.
func (r *Modes) Get(sessionID string) (core.PermissionMode, bool) {
	if r == nil {
		return "", false
	}
	r.mu.Lock()
	m, ok := r.modes[sessionID]
	r.mu.Unlock()
	if !ok && r.Load != nil && sessionID != "" {
		stored, err := r.Load(sessionID)
		if err != nil {
			slog.Warn("read the permission mode; asking as in manual", "session_id", sessionID, "err", err)
			return core.PermManual, true
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if m, ok = r.modes[sessionID]; !ok {
			// "" is remembered too: only Set changes it from here on.
			m = stored
			r.modes[sessionID] = m
		}
	}
	return m, m != ""
}

// Set records a session's mode. An error means that it applies now but could
// not be stored.
func (r *Modes) Set(sessionID string, m core.PermissionMode) error {
	return r.set(sessionID, m, false)
}

func (r *Modes) set(sessionID string, m core.PermissionMode, override bool) error {
	if r == nil || sessionID == "" {
		return nil
	}
	r.saving.Lock()
	defer r.saving.Unlock()
	r.mu.Lock()
	same := r.modes[sessionID] == m && !r.unsaved[sessionID]
	r.modes[sessionID] = m
	if override {
		r.override[sessionID] = true
	}
	r.mu.Unlock()
	if r.Save == nil || same {
		return nil
	}
	err := r.Save(sessionID, m)
	r.mu.Lock()
	r.unsaved[sessionID] = err != nil
	r.mu.Unlock()
	return err
}

// SetDuringWorkflow records a mode the person chose while a workflow was
// active. It overrides the phase's permission-mode ceiling.
func (r *Modes) SetDuringWorkflow(sessionID string, m core.PermissionMode) error {
	return r.set(sessionID, m, true)
}

// OverridesCeiling reports whether the session's mode was chosen during an
// active workflow, so phase ceilings no longer narrow it.
func (r *Modes) OverridesCeiling(sessionID string) bool {
	if r == nil || sessionID == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.override[sessionID]
}

// ClearCeilingOverride makes a later workflow's phase ceilings apply again.
func (r *Modes) ClearCeilingOverride(sessionID string) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.override, sessionID)
}

func (r *Modes) allowed(sessionID, key string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rules[sessionID][key]
}

func (r *Modes) allow(sessionID, key string) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rules[sessionID] == nil {
		r.rules[sessionID] = map[string]bool{}
	}
	r.rules[sessionID][key] = true
}

// permClass is what kind of action a tool call is.
type permClass int

const (
	permEdit     permClass = iota // write, edit
	permExec                      // bash
	permWeb                       // web_fetch, web_search
	permExternal                  // MCP and other external tools
)

// permissionMode is the mode in force for this run right now. A mode the
// person changes during an active workflow overrides that phase's ceiling,
// so permission modes stay changeable during a goal flow; a mode selected
// before the flow starts still respects the read-only phase ceilings.
func permissionMode(cfg *Config) core.PermissionMode {
	m := basePermissionMode(cfg)
	if cfg.Session != nil && cfg.Modes.OverridesCeiling(cfg.Session.ID) {
		return m
	}
	return core.NarrowPermissionMode(m, cfg.ModeCeiling)
}

func basePermissionMode(cfg *Config) core.PermissionMode {
	if cfg.Session != nil {
		if m, ok := cfg.Modes.Get(cfg.Session.ID); ok && m != "" {
			return m
		}
	}
	if m := cfg.Execution.PermissionMode; m != "" {
		return m
	}
	if cfg.Task != nil && cfg.Task.Execution.PermissionMode != "" {
		return cfg.Task.Execution.PermissionMode
	}
	if cfg.DefaultPermission != "" {
		return cfg.DefaultPermission
	}
	return core.PermAuto
}

// effectiveMode applies the settings that forbid a mode.
func effectiveMode(cfg *Config) core.PermissionMode {
	m := permissionMode(cfg)
	if (m == core.PermBypass && cfg.NoBypass) || (m == core.PermAuto && cfg.NoAuto) {
		return core.PermManual
	}
	return m
}

// setPermissionMode changes the session's mode and tells clients.
func (e *EngineImpl) setPermissionMode(cfg *Config, m core.PermissionMode) {
	if cfg.Session != nil {
		if err := cfg.Modes.Set(cfg.Session.ID, m); err != nil {
			slog.Warn("store the permission mode", "session_id", cfg.Session.ID, "err", err)
		}
	}
	cfg.Execution.PermissionMode = m
	e.emit(cfg, "permission.mode", map[string]any{"mode": string(m)})
}

// rejected is Claude Code's answer to the model when the user says no.
const rejectedText = "The user doesn't want to proceed with this tool use. The tool use was rejected (nothing was run or changed). STOP what you are doing and wait for the user to tell you how to proceed."

// permit decides whether a tool call may run. It returns nil to go ahead,
// or the result to hand the model instead.
func (e *EngineImpl) permit(ctx context.Context, cfg *Config, class permClass, tool, detail string, sensitive bool) *toolResult {
	if class == permEdit && touchesApprovals(detail) {
		sensitive = true
	}
	r := e.judge(ctx, cfg, class, tool, detail, sensitive)
	if r != nil {
		r.refused = true
	}
	e.endRefusedTurn(cfg, r)
	return r
}

func (e *EngineImpl) judge(ctx context.Context, cfg *Config, class permClass, tool, detail string, sensitive bool) *toolResult {
	mode := effectiveMode(cfg)
	decision, rule := cfg.Rules.decide(tool, detail, cfg.Workspace)
	if class == permExec && decision == ruleAllow && !cfg.Rules.allowsLine(detail) && blockedWrites(cfg, detail) != nil {
		decision = ruleNone // the rule is about the command, not the file it writes
	}
	decision = hookedRule(ctx, decision)
	critical := ""
	if class == permExec && decision != ruleDeny {
		critical = criticalRemoval(cfg, detail)
	}
	switch {
	case decision == ruleDeny:
		r := errorResult("Permission to use %s has been denied by the rule %q in %s. Do not try to get the same effect another way; tell the user what you needed.", tool, rule, cfg.Rules.source(rule))
		return &r
	case critical != "":
		return e.permitCritical(ctx, cfg, detail, critical)
	case mode == core.PermBypass:
		return nil
	case decision == ruleAsk:
		return e.ask(ctx, cfg, class, tool, detail, true)
	case decision == ruleAllow && (mode != core.PermPlan || (class != permEdit && class != permExec)):
		return nil
	}
	switch mode {
	case core.PermPlan:
		switch class {
		case permEdit:
			r := errorResult("Plan mode is on: files cannot be changed yet. Finish researching, then present your plan with exit_plan_mode; the user decides whether you go ahead.")
			return &r
		case permExec:
			if readOnlyCommand(detail) {
				return nil
			}
			r := errorResult("Plan mode is on: only read-only commands run (this one may change something). Finish researching, then present your plan with exit_plan_mode.")
			return &r
		case permWeb:
			return nil
		}
		return e.ask(ctx, cfg, class, tool, detail, false)
	case core.PermAcceptEdits:
		switch {
		case touchesApprovals(detail) && !(class == permExec && readOnlyCommand(detail)):
			// what the person approved is theirs to change
		case class == permEdit:
			return nil
		case class == permExec:
			if readOnlyCommand(detail) || simpleFileCommand(detail) {
				return nil
			}
		}
		return e.ask(ctx, cfg, class, tool, detail, false)
	case core.PermManual, core.PermDontAsk:
		if class == permExec && readOnlyCommand(detail) {
			return nil
		}
		return e.ask(ctx, cfg, class, tool, detail, false)
	}
	// Auto: run, except what looks risky. Claude Code's auto mode refuses
	// those with a reason; an approval policy of "always" (API agents)
	// still goes through the approval gate.
	policy := e.approvalPolicy(cfg)
	if policy == core.ApprovalAlways || (sensitive && permissionPrompt(cfg) == nil && cfg.Approvals != nil && policy != core.ApprovalNever) {
		if err := e.gate(ctx, cfg, tool, detail); err != nil {
			r := errorResult("action denied: %v. You may choose a different approach.", err)
			return &r
		}
		return nil
	}
	if sensitive && policy != core.ApprovalNever {
		return e.autoBlocked(ctx, cfg, class, tool, detail)
	}
	cfg.Modes.autoRan(cfg, class, detail)
	return nil
}

// ask shows Claude Code's permission prompt, honouring "don't ask again"
// rules granted earlier in the session. ruled is set when an ask rule sent
// the action here.
func (e *EngineImpl) ask(ctx context.Context, cfg *Config, class permClass, tool, detail string, ruled bool) *toolResult {
	sessionID := ""
	if cfg.Session != nil {
		sessionID = cfg.Session.ID
	}
	keys, scope := ruleKeys(class, tool, detail, cfg.Workspace)
	why := "" // an allowed command is asked about
	if class == permExec {
		allowed := commandAllowedBySession(cfg.Modes, sessionID, detail, cfg.Workspace)
		writes := blockedWrites(cfg, detail)
		if allowed && writes == nil || cfg.Modes.allowed(sessionID, exactLine+detail) {
			return nil
		}
		if writes != nil {
			if d, _ := cfg.Rules.decide(tool, detail, cfg.Workspace); d == ruleAllow || allowed && !ruled {
				why = writes.text()
			}
			keys, scope = []string{exactLine + detail}, scopeExact
			if writes.unknown || hasSubstitution(detail) {
				keys, scope = nil, "" // the same text may write another file
			}
		}
	} else if len(keys) == 1 && cfg.Modes.allowed(sessionID, keys[0]) {
		return nil
	}
	if effectiveMode(cfg) == core.PermDontAsk {
		r := errorResult("This action needs permission and the session is in dontAsk mode, so it was refused. %sAn allow rule in the settings (permissions.allow) can permit it; tell the user what you needed.", strings.TrimPrefix(why+" ", " "))
		return &r
	}
	if r, done := e.permissionHook(ctx, cfg, ruled); done {
		return r
	}
	if name := promptToolName(cfg); name != "" {
		return e.askPromptTool(ctx, cfg, name, class, tool, detail)
	}
	if permissionPrompt(cfg) == nil {
		// Nobody here can answer: the approval gate decides, if any.
		if cfg.Approvals != nil {
			if err := e.gate(ctx, cfg, tool, detail); err != nil {
				r := errorResult("action denied: %v. You may choose a different approach.", err)
				return &r
			}
			return nil
		}
		r := errorResult("This action needs the user's permission (%s mode), and nobody can be asked here. %sReport what you need to do instead of doing it.", modeWord(effectiveMode(cfg)), strings.TrimPrefix(why+" ", " "))
		return &r
	}
	q, always := permissionQuestion(class, tool, detail, scope, why, cfg)
	file := ""
	rule := projectRule(cfg, class, tool, detail, func(d ruleDecision) ruleDecision { return hookedRule(ctx, d) })
	if rule != "" {
		if file = cfg.RuleStore.File(); file != "" {
			offerRule(cfg, &q, rule, file)
		}
	}
	answers, err := permissionPrompt(cfg)(ctx, []core.Question{q})
	if err != nil {
		if errors.Is(err, ErrDeclined) {
			return stopResult()
		}
		r := errorResult("permission prompt failed: %v", err)
		return &r
	}
	switch a := answers[q.Question]; {
	case a == "Yes":
		return nil
	case a == always && always != "":
		if class == permEdit {
			e.setPermissionMode(cfg, core.PermAcceptEdits)
		}
		for _, key := range keys {
			cfg.Modes.allow(sessionID, key)
		}
		return nil
	case a == alwaysInProject && file != "":
		e.saveRule(cfg, rule, file)
		return nil
	}
	if a := answers[q.Question]; a != "" && !strings.HasPrefix(a, "No") {
		// "Type something else": the user's words go to the model.
		r := errorResult("%s The user said: %s", rejectedText, a)
		r.stop = true
		return &r
	}
	return stopResult()
}

func stopResult() *toolResult {
	r := errorResult(rejectedText)
	r.stop = true
	return &r
}

// permissionQuestion is the prompt for one action, and the label of its
// "don't ask again" choice, "" when there is none (no scope to show).
func permissionQuestion(class permClass, tool, detail, scope, why string, cfg *Config) (core.Question, string) {
	var header, what, always string
	switch class {
	case permEdit:
		verb := "Edit"
		if tool == "write" {
			verb = "Write"
		}
		header, what = "Edit file", verb+" "+detail
		always = "Yes, allow all edits during this session (shift+tab)"
	case permExec:
		header, what = "Bash command", detail
		always = fmt.Sprintf("Yes, and don't ask again for %s commands this session", scope)
		if scope == scopeExact {
			always = "Yes, and don't ask again for exactly this command this session"
		}
		if why != "" {
			what += "\n\n" + why
		}
	case permWeb:
		header, what = "Web", fmt.Sprintf("%s %s", toolTitle(tool), detail)
		always = fmt.Sprintf("Yes, and don't ask again for %s this session", scope)
	default:
		header, what = "Tool use", fmt.Sprintf("%s %s", tool, previewDetail(detail))
		always = fmt.Sprintf("Yes, and don't ask again for %s this session", tool)
	}
	options := []core.QuestionOption{{Label: "Yes"}, {Label: always}, {Label: "No, and tell OnlyBash what to do differently (esc)"}}
	if class == permExec && scope == "" {
		options, always = append(options[:1], options[2]), ""
	}
	return core.Question{
		Kind:     core.QuestionPermission,
		Header:   header,
		Question: what + "\n\nDo you want to proceed?",
		Options:  options,
	}, always
}

func toolTitle(tool string) string {
	switch tool {
	case "web_fetch":
		return "Fetch"
	case "web_search":
		return "Web Search"
	}
	return tool
}

func previewDetail(s string) string {
	if r := []rune(s); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return s
}

func modeWord(m core.PermissionMode) string {
	switch m {
	case core.PermManual:
		return "manual"
	case core.PermAcceptEdits:
		return "accept edits"
	case core.PermPlan:
		return "plan"
	case core.PermBypass:
		return "bypass permissions"
	case core.PermDontAsk:
		return "don't ask"
	}
	return "auto"
}

// exactLine starts the key of an answer for one command line as written, and
// scopeExact stands for it in the prompt.
const (
	exactLine  = "line:"
	scopeExact = "exact"
)

// ruleKeys are what a "don't ask again" answer covers: command prefixes
// ("git status", "npm"), a web host, or a tool.
func ruleKeys(class permClass, tool, detail, root string) (keys []string, scope string) {
	switch class {
	case permEdit:
		return nil, ""
	case permExec:
		prefixes := sessionPrefixes(detail, root)
		for _, p := range prefixes {
			keys = append(keys, "bash:"+p)
		}
		return keys, joinWords(prefixes)
	case permWeb:
		host := detail
		if u, err := url.Parse(detail); err == nil && u.Host != "" {
			host = u.Hostname()
		} else if tool == "web_search" {
			return []string{"web_search"}, "web searches"
		}
		return []string{"web:" + host}, host
	}
	return []string{"tool:" + tool}, tool
}

// commandAllowedBySession allows a command when every part of it is
// read-only, covered by a "don't ask again" answer, or a cd into the project.
func commandAllowedBySession(m *Modes, sessionID, cmd, root string) bool {
	parts := splitCommand(cmd)
	if len(parts) == 0 {
		return false
	}
	for i, s := range parts {
		if readOnlyCommand(s.text) || i == 0 && entersProject(cmd, parts, root) {
			continue
		}
		if p := commandPrefix(s.text); s.subst || p == "" || !m.allowed(sessionID, "bash:"+p) {
			return false
		}
	}
	return true
}

// twoWord commands are keyed by their subcommand too.
var twoWord = map[string]bool{"git": true, "go": true, "npm": true, "pnpm": true, "yarn": true, "cargo": true, "docker": true, "kubectl": true, "make": false, "pip": true, "uv": true, "bun": true}

// commandPrefix is the program (and subcommand) a command runs.
func commandPrefix(seg string) string {
	f := commandWords(seg)
	if len(f) == 0 {
		return ""
	}
	if twoWord[f[0]] && len(f) > 1 && !strings.HasPrefix(f[1], "-") {
		return f[0] + " " + f[1]
	}
	return f[0]
}

// commandWords splits a segment into words, skipping VAR=value prefixes.
func commandWords(seg string) []string {
	f := strings.Fields(seg)
	for len(f) > 0 && strings.Contains(f[0], "=") && !strings.HasPrefix(f[0], "-") {
		f = f[1:]
	}
	if len(f) > 0 {
		f[0] = filepath.Base(f[0])
	}
	return f
}

func firstSegment(cmd string) string {
	if s := commandSegments(cmd); len(s) > 0 {
		return s[0]
	}
	return cmd
}

// commandSegments splits on ;, &, &&, ||, | and newlines (quotes are not
// parsed, which only makes the checks stricter).
func commandSegments(cmd string) []string {
	var out []string
	start := 0
	add := func(end int) {
		if s := strings.TrimSpace(cmd[start:end]); s != "" {
			out = append(out, s)
		}
		start = end + 1
	}
	for i := range len(cmd) {
		if isSeparator(cmd, i) {
			add(i)
		}
	}
	if start <= len(cmd) {
		add(len(cmd))
	}
	return out
}

var readOnlyPrograms = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "wc": true, "grep": true, "rg": true, "ag": true,
	"pwd": true, "echo": true, "printf": true, "which": true, "whereis": true, "type": true, "file": true,
	"stat": true, "du": true, "df": true, "tree": true, "less": true, "more": true, "sort": true, "uniq": true,
	"cut": true, "tr": true, "diff": true, "cmp": true, "basename": true, "dirname": true, "realpath": true,
	"readlink": true, "date": true, "whoami": true, "id": true, "uname": true, "env": true, "printenv": true,
	"true": true, "false": true, "test": true, "[": true, "jq": true, "column": true, "nl": true, "od": true,
	"xxd": true, "hexdump": true, "md5sum": true, "sha256sum": true, "sha1sum": true, "ps": true, "free": true,
	"uptime": true, "hostname": true, "awk": true, "sed": true, "find": true, "fd": true, "git": true, "go": true,
}

var readOnlyGit = map[string]bool{
	"status": true, "log": true, "diff": true, "show": true, "rev-parse": true, "ls-files": true, "blame": true,
	"grep": true, "describe": true, "shortlog": true, "reflog": true, "ls-tree": true, "cat-file": true,
	"remote": true, "branch": true, "tag": true, "config": true, "worktree": true,
}

var readOnlyGo = map[string]bool{"doc": true, "list": true, "version": true, "env": true, "vet": true}

// readOnlyCommand reports whether a command only reads: every part runs a
// known read-only program, nothing is redirected into a file, and no
// part uses a writing flag (sed -i, find -delete, git branch -D …).
func readOnlyCommand(cmd string) bool {
	segs := commandSegments(cmd)
	if len(segs) == 0 {
		return false
	}
	for _, s := range segs {
		if !readOnlySegment(s) {
			return false
		}
	}
	return true
}

func readOnlySegment(seg string) bool {
	if strings.ContainsAny(seg, "`") || strings.Contains(seg, "$(") {
		return false
	}
	if redirectsToFile(seg) {
		return false
	}
	if t, ok := strings.CutPrefix(strings.TrimSpace(seg), ">"); ok && strings.TrimSpace(t) == "/dev/null" {
		return true // what is left of "cmd &>/dev/null"
	}
	f := commandWords(seg)
	if len(f) == 0 || !readOnlyPrograms[f[0]] {
		return false
	}
	args := strings.Join(f[1:], " ")
	switch f[0] {
	case "sed":
		return !strings.Contains(" "+args, " -i") && !strings.Contains(args, "--in-place")
	case "find", "fd":
		for _, bad := range []string{"-delete", "-exec", "-execdir", "-ok", "-fprint", "-fls", "-x ", "--exec"} {
			if strings.Contains(args+" ", bad) {
				return false
			}
		}
	case "awk":
		return !strings.Contains(args, "system(") && !strings.Contains(args, "print >") && !strings.Contains(args, "printf >")
	case "env":
		return len(f) == 1 // env CMD runs CMD
	case "git":
		if len(f) < 2 || !readOnlyGit[f[1]] {
			return false
		}
		switch f[1] {
		case "branch", "tag", "remote", "worktree":
			for _, a := range f[2:] { // listing only
				switch a {
				case "-v", "-vv", "-a", "-r", "--list", "-l", "--show-current", "list", "--all":
				default:
					return false
				}
			}
		case "config":
			return strings.Contains(args, "--get") || strings.Contains(args, "--list") || args == "-l"
		}
	case "go":
		return len(f) > 1 && readOnlyGo[f[1]]
	}
	return true
}

// redirectsToFile reports a > or >> into anything but /dev/null or a
// file descriptor.
func redirectsToFile(seg string) bool {
	for i := 0; i < len(seg); i++ {
		if seg[i] != '>' {
			continue
		}
		rest := strings.TrimLeft(seg[i+1:], ">")
		rest = strings.TrimSpace(rest)
		target, _, _ := strings.Cut(strings.ReplaceAll(rest, "\t", " "), " ")
		if fd, ok := strings.CutPrefix(target, "&"); ok && strings.Trim(fd, "0123456789-") == "" && fd != "" || target == "/dev/null" {
			continue
		}
		return true
	}
	return false
}

// simpleFileCommand is what accept-edits mode also runs without asking,
// as Claude Code does: creating, copying and moving files.
func simpleFileCommand(cmd string) bool {
	segs := commandSegments(cmd)
	if len(segs) == 0 {
		return false
	}
	for _, s := range segs {
		if readOnlySegment(s) {
			continue
		}
		f := commandWords(s)
		if len(f) == 0 || redirectsToFile(s) {
			return false
		}
		switch f[0] {
		case "mkdir", "touch", "cp", "mv":
		default:
			return false
		}
	}
	return true
}

// permitRead applies deny and ask rules to file reads (Read(…) rules);
// reads are otherwise free in every mode.
func (e *EngineImpl) permitRead(ctx context.Context, cfg *Config, tool, path string) *toolResult {
	d, rule := cfg.Rules.decide(tool, path, cfg.Workspace)
	switch hookedRule(ctx, d) {
	case ruleDeny:
		r := errorResult("Reading %s has been denied by the rule %q in %s.", path, rule, cfg.Rules.source(rule))
		r.refused = true
		return &r
	case ruleAsk:
		if effectiveMode(cfg) != core.PermBypass {
			r := e.ask(ctx, cfg, permExternal, tool, path, true)
			if r != nil {
				r.refused = true
			}
			return r
		}
	}
	return nil
}

// promptToolName is the MCP tool that answers permission prompts
// (--permission-prompt-tool), or "".
func promptToolName(cfg *Config) string {
	if cfg.Task == nil || cfg.NoPrompts {
		return ""
	}
	return strings.TrimSpace(cfg.Task.Metadata["permission_prompt_tool"])
}

// askPromptTool asks an MCP tool instead of the user, with Claude Code's
// contract: the tool gets {"tool_name", "input"} and answers JSON text
// {"behavior": "allow"} or {"behavior": "deny", "message": "..."}.
func (e *EngineImpl) askPromptTool(ctx context.Context, cfg *Config, name string, class permClass, tool, detail string) *toolResult {
	var call *ExternalTool
	for i := range cfg.ExternalTools {
		if cfg.ExternalTools[i].Schema.Name == name {
			call = &cfg.ExternalTools[i]
			break
		}
	}
	if call == nil || call.Call == nil {
		r := errorResult("This action needs permission, and the permission prompt tool %s is not available. Report what you need to do instead of doing it.", name)
		return &r
	}
	key := map[permClass]string{permExec: "command", permEdit: "file_path", permWeb: "url"}[class]
	if key == "" {
		key = "detail"
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{"tool_name": claudeToolName(tool), "input": map[string]string{key: detail}})
	text, isErr, err := call.Call(ctx, bytes.TrimSpace(buf.Bytes()))
	if err != nil || isErr {
		r := errorResult("permission prompt tool %s failed: %v %s", name, err, text)
		return &r
	}
	var answer struct {
		Behavior string `json:"behavior"`
		Message  string `json:"message"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(text)), &answer) != nil {
		r := errorResult("permission prompt tool %s answered something other than JSON: %s", name, text)
		return &r
	}
	if answer.Behavior == "allow" {
		return nil
	}
	msg := answer.Message
	if msg == "" {
		msg = "Permission denied."
	}
	r := errorResult("%s", msg)
	return &r
}

// claudeToolName is the Claude Code name of a built-in tool, as permission
// prompt tools written for Claude Code expect.
func claudeToolName(tool string) string {
	switch tool {
	case "bash":
		return "Bash"
	case "edit":
		return "Edit"
	case "write":
		return "Write"
	case "read", viewImageName:
		return "Read"
	case "web_fetch":
		return "WebFetch"
	case "web_search":
		return "WebSearch"
	case "todo_write":
		return "TodoWrite"
	}
	return tool
}

// permissionPrompt is who answers a permission prompt: the conversation's
// person (Ask), or for a subagent of an interactive conversation the same
// person through PermissionAsk; nil when nobody can be asked.
func permissionPrompt(cfg *Config) AskFunc {
	if cfg.Ask != nil {
		return cfg.Ask
	}
	return cfg.PermissionAsk
}
