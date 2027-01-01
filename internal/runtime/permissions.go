package runtime

// Permission modes, ported from Claude Code. Every tool that changes
// something asks permit() first; what happens depends on the session's
// mode:
//
//	mode          file edits   commands                          web, MCP
//	auto          run          risky ones refused with a reason   run
//	                           (a model judges what would run, auto_judge.go)
//	manual        ask          ask unless read-only               ask
//	acceptEdits   run          ask unless read-only or mkdir/…    ask
//	plan          refused      read-only only                     web runs, MCP asks
//	bypass        run          run                                run
//
// An ask rule asks in every mode that can ask, bypass included. So does
// removing the home folder, the disk or the working folder (critical.go).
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
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
	hostshell "github.com/jymchng/onlybash/internal/shell"
)

// Modes holds each session's permission mode and the "don't ask again"
// rules granted in it. The server keeps one for all runs, so a mode the
// user changes mid-run applies at the next tool call.
type Modes struct {
	// Load reads the stored mode of a session this process has no mode of
	// yet; empty when it has none. While it fails the mode is manual, or the
	// one it returns. Save stores a mode that changed; chosen is false for one
	// that a stored turn has as well. Keep notes a mode that Save may not get
	// to, and Drop takes the note away (modes_save.go). They are set before
	// the first use, or not at all.
	Load func(sessionID string) (core.PermissionMode, error)
	Save func(ctx context.Context, sessionID string, m core.PermissionMode, chosen bool) error
	Keep func(sessionID string, m core.PermissionMode) error
	Drop func(sessionID string)
	// LoadRules and KeepRules have the deny and ask rules that hooks made for
	// a conversation outlive the daemon.
	LoadRules func(sessionID string) (StrictRules, error)
	KeepRules func(sessionID string, rules StrictRules) error

	mu       sync.Mutex
	saving   map[string]*modeSaving
	modes    map[string]core.PermissionMode
	rules    map[string]map[string]bool
	dirs     map[string]string // the folder rules are about
	override map[string]bool
	// lent are the modes of runs that have one for themselves (Lend).
	lent map[string]core.PermissionMode
	// beforePlan is the mode from which the model turned plan mode on.
	beforePlan map[string]core.PermissionMode
	// noQuestions are the sessions in plan mode that were in dontAsk mode.
	noQuestions map[string]bool
	auto        map[string]*autoState // what auto mode blocked (auto_blocks.go)
	said        map[string]*said      // what the person wrote (auto_judge.go)
	held        map[string]bool       // questions whose time limit was lifted
	unsaved     map[string]*unstored  // what Save has not taken yet (modes_save.go)
	trying      bool                  // the background stores what is unsaved
	closed      bool
	tryCtx      context.Context // of the tries; stop ends it
	stop        context.CancelFunc
	tries       sync.WaitGroup
	byHooks     map[string]*sessionRules // hook_updates.go
}

// NewModes returns an empty registry.
func NewModes() *Modes {
	return &Modes{modes: map[string]core.PermissionMode{}, rules: map[string]map[string]bool{}, dirs: map[string]string{}, override: map[string]bool{}, unsaved: map[string]*unstored{}}
}

// Get returns a session's mode, if one was set, by this process or before: that
// of the run at work there when it has one for itself.
func (r *Modes) Get(sessionID string) (core.PermissionMode, bool) {
	if r == nil {
		return "", false
	}
	r.mu.Lock()
	m, ok := r.lent[sessionID]
	r.mu.Unlock()
	if ok {
		return m, true
	}
	return r.Own(sessionID)
}

// Lend makes m the mode of the session's run until back is called. It is not
// stored. A mode that somebody chooses meanwhile is the session's, and ends it.
// With rules, what is allowed "for this conversation" during the run ends with
// it too.
func (r *Modes) Lend(sessionID string, m core.PermissionMode, rules bool) (back func()) {
	byHooks := r.hookRules(sessionID)
	allow := byHooks.list("allow")
	r.mu.Lock()
	defer r.mu.Unlock()
	before := maps.Clone(r.rules[sessionID])
	if r.lent == nil {
		r.lent = map[string]core.PermissionMode{}
	}
	r.lent[sessionID] = m
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, ok := r.lent[sessionID]; ok {
			delete(r.lent, sessionID)
			delete(r.beforePlan, sessionID) // that was the run's too
		}
		if rules {
			maps.DeleteFunc(r.rules[sessionID], func(k string, _ bool) bool { return !before[k] })
			byHooks.change("allow", func(now []string) []string {
				return slices.DeleteFunc(now, func(rule string) bool { return !slices.Contains(allow, rule) })
			})
		}
	}
}

// SetInRun is Set for a change that a run makes: of its own mode when it has one.
func (r *Modes) SetInRun(sessionID string, m core.PermissionMode) error {
	if r != nil {
		r.mu.Lock()
		_, lent := r.lent[sessionID]
		if lent {
			if r.lent[sessionID] = m; m != core.PermPlan {
				delete(r.beforePlan, sessionID)
			}
		}
		r.mu.Unlock()
		if lent {
			return nil
		}
	}
	return r.Set(sessionID, m)
}

// Own is Get without what is lent.
func (r *Modes) Own(sessionID string) (core.PermissionMode, bool) {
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
			return core.NarrowPermissionMode(core.PermManual, stored), true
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

// SetDuringWorkflow records a mode the person chose while a workflow was
// active. It overrides the phase's permission-mode ceiling.
func (r *Modes) SetDuringWorkflow(sessionID string, m core.PermissionMode) error {
	r.Choose(sessionID, m)
	r.OverrideCeiling(sessionID)
	return r.Store(sessionID)
}

// OverrideCeiling makes the session's mode count for the phases of the workflow
// that is active, too.
func (r *Modes) OverrideCeiling(sessionID string) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.override[sessionID] = true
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

// planned remembers the mode was, from which the model turned plan mode on.
func (r *Modes) planned(sessionID string, was core.PermissionMode) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.beforePlan == nil {
		r.beforePlan = map[string]core.PermissionMode{}
	}
	r.beforePlan[sessionID] = was
}

// wasBeforePlan is that mode, "" when a person chose plan mode.
func (r *Modes) wasBeforePlan(sessionID string) core.PermissionMode {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.beforePlan[sessionID]
}

func (r *Modes) allowed(sessionID, key string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rules[sessionID][key]
}

// In says which folder a session's turn runs in. What the person or a hook
// allowed for the rest of the session was about the folder it was in, so it
// ends when the conversation goes on in another one (/cd).
func (r *Modes) In(sessionID, dir string) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if was, ok := r.dirs[sessionID]; ok && was != dir {
		delete(r.rules, sessionID)
		if h := r.byHooks[sessionID]; h != nil {
			h.change("allow", func([]string) []string { return nil })
		}
	}
	r.dirs[sessionID] = dir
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
	permCall                      // a skill or a subagent, for an ask rule
)

// permissionMode is the mode in force for this run right now. A mode the
// person changes during an active workflow overrides that phase's ceiling,
// so permission modes stay changeable during a goal flow; a mode selected
// before the flow starts still respects the read-only phase ceilings.
func permissionMode(cfg *Config) core.PermissionMode {
	m := basePermissionMode(cfg)
	if isSubagent(cfg) {
		// The person chose a stricter mode: that is for all who work there now.
		now, _ := cfg.Modes.Get(planConversation(cfg))
		m = core.NarrowPermissionMode(m, now)
	}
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
	var err error
	if cfg.Session != nil {
		err = cfg.Modes.SetInRun(cfg.Session.ID, m)
	}
	cfg.Execution.PermissionMode = m
	e.emit(cfg, "permission.mode", map[string]any{"mode": string(m)})
	if err != nil {
		slog.Warn("store the permission mode", "session_id", cfg.Session.ID, "err", err)
		e.emit(cfg, "permission.unsaved", map[string]any{"mode": string(m), "message": ModeUnsaved(err)})
	}
}

// rejected is Claude Code's answer to the model when the user says no.
const rejectedText = "The user doesn't want to proceed with this tool use. The tool use was rejected (nothing was run or changed). STOP what you are doing and wait for the user to tell you how to proceed."

// permit decides whether a tool call may run. It returns nil to go ahead,
// or the result to hand the model instead.
func (e *EngineImpl) permit(ctx context.Context, cfg *Config, class permClass, tool, detail string, sensitive bool) *toolResult {
	if r := cfg.apart(class, detail); r != nil {
		return r
	}
	own := cfg.changesApprovals(class, detail)
	if own || class == permEdit && touchesApprovals(detail, cfg.Workspace) {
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
	asked := cfg.Rules.asks(ctx, decision, rule)
	decision = hookedRule(ctx, decision)
	if decision == ruleAllow && cfg.changesApprovals(class, detail) {
		decision = ruleNone
	}
	critical := ""
	if class == permExec && decision != ruleDeny {
		critical = criticalRemoval(cfg, detail)
	}
	switch {
	case decision == ruleDeny:
		return cfg.Rules.deniedAnswer(tool, rule)
	case critical != "":
		return e.permitCritical(ctx, cfg, detail, critical)
	case class == permExec && (mode != core.PermPlan || readOnlyCommand(detail, cfg.Workspace)) && keysInCommand(detail, cfg.Workspace) != "":
		return e.permitKeys(ctx, cfg, class, tool, detail)
	case mode != core.PermPlan && cfg.asksAnyway(class, detail):
		return e.permitCareful(ctx, cfg, class, tool, detail)
	case mode == core.PermBypass && asked == "": // a hook's ask does not count here
		return nil
	case decision == ruleAsk:
		return e.ask(ctx, cfg, class, tool, detail, true, asked)
	case decision == ruleAllow && mode == core.PermAuto && hookedRule(ctx, ruleNone) != ruleAllow && cfg.judged(class, tool, detail):
		// The rule lets it run; the judge may still stop it.
		return e.autoJudge(ctx, cfg, class, tool, detail, false)
	case decision == ruleAllow && (mode != core.PermPlan || (class != permEdit && class != permExec)):
		return nil
	}
	switch mode {
	case core.PermPlan:
		switch class {
		case permEdit:
			r := errorResult("Plan mode is on: files cannot be changed yet. Finish researching, then present your plan with exit_plan_mode; the user decides whether you go ahead.")
			r.why("plan_mode")
			return &r
		case permExec:
			return e.permitPlanned(ctx, cfg, tool, detail, decision)
		case permWeb:
			return nil
		}
		return e.ask(ctx, cfg, class, tool, detail, false, "")
	case core.PermAcceptEdits:
		switch {
		case class == permEdit && cfg.changesApprovals(class, detail), touchesApprovals(detail, cfg.Workspace) && !(class == permExec && readOnlyCommand(detail, cfg.Workspace)):
			// what the person approved is theirs to change
		case class == permEdit:
			return nil
		case class == permExec:
			if readOnlyCommand(detail, cfg.Workspace) || changesOwnFiles(cfg, detail) {
				return nil
			}
		}
		return e.ask(ctx, cfg, class, tool, detail, false, "")
	case core.PermManual, core.PermDontAsk:
		if class == permExec && readOnlyCommand(detail, cfg.Workspace) {
			return nil
		}
		return e.ask(ctx, cfg, class, tool, detail, false, "")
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
	sensitive = sensitive && policy != core.ApprovalNever
	if sensitive && !(class == permExec && cfg.judgeDecides(detail)) {
		return e.autoBlocked(ctx, cfg, class, tool, detail, "")
	}
	if r := e.autoJudge(ctx, cfg, class, tool, detail, sensitive); r != nil {
		return r
	}
	cfg.Modes.autoRan(cfg, class, detail)
	return nil
}

// ask shows Claude Code's permission prompt, honouring "don't ask again"
// rules granted earlier in the session. ruled is set when an ask rule or a
// hook sent the action here; asked says for a refusal which rule it was.
func (e *EngineImpl) ask(ctx context.Context, cfg *Config, class permClass, tool, detail string, ruled bool, asked string) *toolResult {
	sessionID := ""
	if cfg.Session != nil {
		sessionID = cfg.Session.ID
	}
	keys, scope := ruleKeys(class, tool, detail, cfg.Workspace)
	why := "" // an allowed command is asked about
	if cfg.changesApprovals(class, detail) {
		ruled, keys, scope = true, nil, "" // no answer is about the next one
	} else if class == permExec {
		allowed := commandAllowedBySession(cfg.Modes, sessionID, detail, cfg.Workspace)
		if asked != "" {
			allowed = allowed && cfg.Rules.answered(cfg.Modes, sessionID, detail, cfg.Workspace)
			keys, scope = cfg.Rules.askedKeys(detail, cfg.Workspace, keys, scope)
		}
		if effectiveMode(cfg) == core.PermPlan && answersAnyCode(detail, cfg.Workspace) {
			// As a rule for such a program, the answer does not count here.
			allowed, keys, scope = false, []string{exactLine + detail}, scopeExact
			if hasSubstitution(detail) {
				keys, scope = nil, ""
			}
		}
		writes := blockedWrites(cfg, detail)
		if effectiveMode(cfg) == core.PermAcceptEdits {
			// Here echo x > file and cp ask because of the file they write.
			if writes = blockedFiles(cfg, core.PermAcceptEdits, detail, written); writes != nil {
				why = "It would write to " + writes.list() + "."
			}
		}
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
	} else if class == permExternal && asked != "" && cfg.Rules.asksParam(tool, detail) {
		keys, scope = nil, "" // an answer about the tool is none about this value
	} else if len(keys) == 1 && cfg.Modes.allowed(sessionID, keys[0]) {
		return nil
	}
	if effectiveMode(cfg) == core.PermDontAsk {
		r := errorResult("This action needs permission and the session is in dontAsk mode, so it was refused. %s%sAn allow rule in the settings (permissions.allow) can permit it; tell the user what you needed.", asked, strings.TrimPrefix(why+" ", " "))
		return &r
	}
	rule := projectRule(cfg, class, tool, detail, func(d ruleDecision) ruleDecision { return hookedRule(ctx, d) })
	if r, done := e.permissionHook(ctx, cfg, ruled, ruleOfPrompt(cfg, rule)); done {
		return r
	}
	if name := promptToolName(cfg); name != "" {
		return e.askPromptTool(ctx, cfg, name, class, tool, detail)
	}
	if permissionPrompt(cfg) == nil {
		// Nobody here can answer: the approval gate decides, if any.
		if cfg.Approvals != nil {
			if err := e.gate(ctx, cfg, tool, detail); err != nil {
				r := errorResult("action denied: %v. %sYou may choose a different approach.", err, asked)
				return &r
			}
			return nil
		}
		r := errorResult("This action needs the user's permission (%s mode), and nobody can be asked here. %s%sReport what you need to do instead of doing it.", modeWord(effectiveMode(cfg)), asked, strings.TrimPrefix(why+" ", " "))
		return &r
	}
	q, always := permissionQuestion(class, tool, detail, scope, why, cfg)
	file := ""
	if rule != "" {
		if file = cfg.RuleStore.File(); file != "" {
			offerRule(cfg, &q, rule, file)
		}
	}
	auto := offerAuto(cfg, &q, class, ruled)
	a, comment, err := askPermission(ctx, permissionPrompt(cfg), q)
	if err != nil {
		if errors.Is(err, ErrDeclined) {
			return stopResult()
		}
		r := errorResult("permission prompt failed: %v", err)
		return &r
	}
	switch {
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
	case auto && a == switchToAuto:
		e.setPermissionMode(cfg, core.PermAuto)
		return nil
	}
	return declineResult(a, comment)
}

//go:noinline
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
	case permCall:
		header, what = "Tool use", strings.TrimSpace(toolTitle(tool)+" "+previewDetail(detail))
		always = fmt.Sprintf("Yes, and don't ask again for %s this session", scope)
	default:
		header, what = "Tool use", fmt.Sprintf("%s %s", tool, previewDetail(detail))
		always = fmt.Sprintf("Yes, and don't ask again for %s this session", tool)
	}
	again := core.QuestionOption{Label: always}
	if class == permExec && scope != scopeExact && slices.ContainsFunc(strings.Split(scope, "`"), onlyReads) {
		again.Description = "asks again if an option may run a program or write a file"
	}
	options := []core.QuestionOption{{Label: "Yes", Scope: core.ScopeOnce}, again, {Label: "No, and tell OnlyBash what to do differently (esc)", Scope: core.ScopeNo}}
	if (class == permExec || class == permExternal || tool == spawnToolName) && scope == "" {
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
	case "skill":
		return "Skill"
	case "task":
		return "Task"
	case spawnToolName:
		return "Start a session"
	}
	return tool
}

// previewDetail is what a person decides about: all of it, unless it is more
// than anybody reads.
func previewDetail(s string) string {
	const most = 20000
	if r := []rune(s); len(r) > most {
		return fmt.Sprintf("%s…\n\n%d more characters are NOT SHOWN.", string(r[:most]), len(r)-most)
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
		prefixes, exact := sessionPrefixes(detail, root)
		if exact && !hasSubstitution(detail) { // which may run something else tomorrow
			return []string{exactLine + detail}, scopeExact
		}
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
	if tool == spawnToolName {
		return nil, "" // each is another task
	}
	if class == permCall {
		named, _, _ := strings.Cut(detail, "\n")
		return []string{"call:" + tool + " " + named}, strings.TrimSpace(toolTitle(tool) + " " + named)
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
	changed := changesLookup(parts)
	for i, s := range parts {
		if !changed && readOnlyCommand(s.text, root) || i == 0 && entersProject(cmd, parts, root) {
			continue
		}
		if p, _ := sessionPrefix(s.text); s.subst || p == "" || definesFunction(s.text) || !m.allowed(sessionID, "bash:"+p) {
			return false
		}
	}
	return true
}

// twoWord commands are keyed by their subcommand too.
var twoWord = map[string]bool{"git": true, "go": true, "npm": true, "pnpm": true, "yarn": true, "cargo": true, "docker": true, "kubectl": true, "make": false, "pip": true, "uv": true, "bun": true}

// commandPrefix is the program (and subcommand) a command runs, with the
// folder and the variables that make it another program than its name says.
func commandPrefix(seg string) string {
	set, f, clear := splitAssignments(seg)
	if len(f) == 0 || !clear {
		return ""
	}
	set = append(set, f[0])
	if twoWord[filepath.Base(f[0])] && len(f) > 1 && !strings.HasPrefix(f[1], "-") {
		set = append(set, f[1])
	}
	return strings.Join(set, " ")
}

//go:noinline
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
		if s := strings.Trim(cmd[start:end], blanks); s != "" {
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

// readOnlyCommand reports whether a command only reads: every part runs a
// known read-only program from outside the project (root), nothing is
// redirected into a file, and no argument makes it do more (command_options.go).
func readOnlyCommand(cmd, root string) bool {
	parts := splitCommand(cmd)                                                        // ; and | in quotes are text
	if len(parts) == 0 || changesVariable(cmd) || hostshell.IsCmd(hostshell.Path()) { // sort /O writes, and cmd.exe has such more
		return false
	}
	for _, p := range parts {
		if p.subst || !readOnlySegment(joinLines(p.text), root) {
			return false
		}
	}
	return true
}

func readOnlySegment(seg, root string) bool {
	if hasSubstitution(seg) || changesVariable(seg) {
		return false
	}
	if redirectsToFile(seg) {
		return false
	}
	if t, ok := strings.CutPrefix(strings.TrimSpace(seg), ">"); ok && strings.TrimSpace(t) == "/dev/null" {
		return true // what is left of "cmd &>/dev/null"
	}
	for _, c := range readCommands(seg) {
		if len(outputFiles(c)) > 0 {
			return false
		}
	}
	f := programWords(seg, root)
	if len(f) == 0 || !readOnlyPrograms[f[0]] || setsByName(f) {
		return false
	}
	args, ok := readArguments(seg)
	before := len(shellFields(seg)) - len(f) // variables
	return ok && len(args) > before && readOnlyArguments(f[0], args[before+1:])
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

// permitRead applies deny and ask rules to file reads (Read(…) rules);
// reads are otherwise free in every mode.
func (e *EngineImpl) permitRead(ctx context.Context, cfg *Config, tool, path string) *toolResult {
	if cfg.BlockReads && !cfg.mayReach(path, false) {
		return outsideResult(path, false)
	}
	d, rule := cfg.Rules.decide(tool, path, cfg.Workspace)
	switch hookedRule(ctx, d) {
	case ruleDeny:
		r := errorResult("Reading %s has been denied by the rule %q in %s.", path, rule, cfg.Rules.source(rule))
		r.byRule(cfg.Rules, rule)
		r.refusal["path"] = visibleCommand(path)
		r.refused = true
		return &r
	case ruleAsk:
		asked := cfg.Rules.asks(ctx, d, rule)
		if asked != "" || effectiveMode(cfg) != core.PermBypass {
			r := e.ask(ctx, cfg, permExternal, tool, path, true, asked)
			if r != nil {
				r.refused = true
			}
			return r
		}
	}
	if k := findOwnKeys(); k.is(path) {
		return e.permitKeys(ctx, cfg, permExternal, tool, path)
	}
	return nil
}

// promptToolName is the MCP tool that answers permission prompts
// (--permission-prompt-tool), or "".
//
//go:noinline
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
	if strings.HasPrefix(tool, "task_") {
		return "Task" + strings.ToUpper(tool[5:6]) + tool[6:]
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
