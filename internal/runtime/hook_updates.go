package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
)

// sessionRules are the rules that PermissionRequest hooks made for a
// conversation. Its runs share them.
type sessionRules struct {
	mu    sync.RWMutex
	lists map[string][]string // allow, ask, deny
	keep  func(StrictRules) error
}

// StrictRules are the rules of a conversation that a restart must not lose:
// those that allow less.
type StrictRules struct {
	Deny []string `json:"deny,omitempty"`
	Ask  []string `json:"ask,omitempty"`
}

func (s *sessionRules) list(name string) []string {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lists[name]
}

func (s *sessionRules) change(name string, change func(old []string) []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lists[name] = change(slices.Clone(s.lists[name]))
}

// changeKept is change, and has the rules that allow less outlive the daemon.
// The change holds also when that fails.
func (s *sessionRules) changeKept(name string, change func(old []string) []string) error {
	s.change(name, change)
	if name == "allow" || s.keep == nil {
		return nil
	}
	return s.keep(StrictRules{Deny: s.list("deny"), Ask: s.list("ask")})
}

// hookRules are the sessionRules of a conversation, at first with what a daemon
// before this one kept of them.
func (r *Modes) hookRules(conversation string) *sessionRules {
	r.mu.Lock()
	have := r.byHooks[conversation]
	r.mu.Unlock()
	if have != nil {
		return have
	}
	fresh := &sessionRules{lists: map[string][]string{}}
	if r.LoadRules != nil {
		kept, err := r.LoadRules(conversation)
		if err != nil {
			slog.Warn("read the rules that hooks made for a conversation", "session_id", conversation, "err", err)
		}
		fresh.lists["deny"], fresh.lists["ask"] = kept.Deny, kept.Ask
		fresh.keep = func(s StrictRules) error { return r.KeepRules(conversation, s) }
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byHooks == nil {
		r.byHooks = map[string]*sessionRules{}
	}
	if r.byHooks[conversation] == nil {
		r.byHooks[conversation] = fresh
	}
	return r.byHooks[conversation]
}

// useHookRules has a run follow the rules that hooks made before it, or make
// while it runs.
func (cfg *Config) useHookRules() {
	if cfg.Hooks == nil || cfg.Modes == nil || cfg.Session == nil {
		return
	}
	if cfg.Rules == nil {
		cfg.Rules = &PermissionRules{}
	}
	conversation := cfg.Session.ID
	if cfg.HookFields != nil && cfg.HookFields.Conversation != "" {
		conversation = cfg.HookFields.Conversation
	}
	cfg.Rules.byHooks = cfg.Modes.hookRules(conversation)
}

// asks are the ask rules in force now.
func (r *PermissionRules) askRules() []string {
	if more := r.byHooks.list("ask"); len(more) > 0 {
		return append(slices.Clone(r.Ask), more...)
	}
	return r.Ask
}

// RuleEditor is a RuleStore that also takes what a hook's updatedPermissions
// ask for. where is localSettings or userSettings; file is what it changed.
type RuleEditor interface {
	Edit(where, list, rule string, add bool) (file string, err error)
}

var updateTool = lazyregexp.New(`^[A-Za-z][A-Za-z0-9_*.-]*$`)

// hookUpdates does what the updatedPermissions of a PermissionRequest hook ask
// for, and says for the person what was done and what not. A file that is
// shared with others is never written, and bypass mode never turned on.
func (e *EngineImpl) hookUpdates(cfg *Config, updates []hooks.Update) (said []string) {
	not := func(format string, a ...any) { said = append(said, "not changed: "+fmt.Sprintf(format, a...)) }
	for i := range updates {
		u := &updates[i]
		switch u.Type {
		case "addRules", "removeRules", "replaceRules":
			for _, line := range e.hookRuleUpdate(cfg, u) {
				said = append(said, line)
			}
		case "setMode":
			mode, ok := core.ParsePermissionMode(u.Mode)
			switch {
			case !ok:
				not("%q is no permission mode", u.Mode)
			case mode == core.PermBypass:
				not("a hook cannot turn on bypass mode")
			case mode == core.PermAuto && cfg.NoAuto:
				not("auto mode is turned off in the settings")
			case isSubagent(cfg):
				not("a subagent has the permission mode of its conversation")
			case mode != effectiveMode(cfg):
				e.setPermissionMode(cfg, mode)
				said = append(said, "permission mode "+modeWord(mode)+" for this conversation")
			}
		case "addDirectories", "removeDirectories":
			not("%s: folders are yours to add, with /add-dir", u.Type)
		default:
			not("%q is not known", u.Type)
		}
	}
	return said
}

func (e *EngineImpl) hookRuleUpdate(cfg *Config, u *hooks.Update) (said []string) {
	refuse := func(why string) []string { return append(said, "not changed: "+why) }
	switch {
	case u.Behavior != "allow" && u.Behavior != "ask" && u.Behavior != "deny":
		return refuse(fmt.Sprintf("behavior %q is not known", u.Behavior))
	case cfg.ManagedRulesOnly:
		return refuse("only the administrator's rules count here")
	case cfg.Rules == nil || cfg.Rules.byHooks == nil:
		return refuse("there is no conversation to keep a rule for")
	case u.Destination == "projectSettings":
		return refuse("a hook cannot write the settings that the project shares; localSettings are your own")
	case u.Type == "replaceRules" && u.Destination != "session":
		return refuse("replaceRules works for the session only")
	}
	if u.Type == "removeRules" && u.Behavior != "allow" && u.Destination != "session" {
		return refuse("only you can take " + u.Behavior + " rules out of your settings")
	}
	var rules []string
	for _, r := range u.Rules {
		rule := r.Text()
		if !updateTool.MatchString(r.Tool) || len([]rune(rule)) > maxSavedRule || visibleCommand(rule) != rule || strings.ContainsAny(rule, "\n\r") {
			return refuse("a rule for " + truncateRunes(visibleCommand(r.Tool), 40) + " cannot be read")
		}
		if u.Behavior == "allow" && u.Type != "removeRules" && (touchesApprovals(rule) || strings.HasPrefix(rule, "BashUnsandboxed")) {
			return refuse("only you can allow " + rule)
		}
		rules = append(rules, rule)
	}
	add, where := u.Type != "removeRules", "for this conversation"
	if u.Destination != "session" {
		editor, ok := cfg.RuleStore.(RuleEditor)
		if !ok {
			return refuse("rules cannot be saved here")
		}
		for _, rule := range rules {
			file, err := editor.Edit(u.Destination, u.Behavior, rule, add)
			if err != nil {
				return refuse(err.Error())
			}
			where = "in " + file
		}
	}
	err := cfg.Rules.byHooks.changeKept(u.Behavior, func(old []string) []string {
		if u.Type == "replaceRules" {
			return rules
		}
		old = slices.DeleteFunc(old, func(r string) bool { return slices.Contains(rules, r) })
		if add {
			old = append(old, rules...)
		}
		return old
	})
	verb := map[string]string{"addRules": "added", "removeRules": "removed", "replaceRules": "replaced by"}[u.Type]
	said = append(said, fmt.Sprintf("%s rules %s %s: %s", u.Behavior, verb, where, strings.Join(rules, ", ")))
	if err != nil {
		slog.Warn("keep the rules that hooks made for a conversation", "err", err)
		said = append(said, "that holds until OnlyBash stops; it could not be stored: "+err.Error())
	}
	return said
}

// hookDid tells the person what a hook changed.
func (e *EngineImpl) hookDid(cfg *Config, event, id, what string) {
	data := map[string]any{"event": event, "outcome": "changed", "message": truncateRunes(what, hookTextMax)}
	if id != "" {
		data["tool_call_id"] = id
	}
	e.emit(cfg, "hook.finished", data)
}

// hookChanges does what goes with the yes of a PermissionRequest hook. The
// result is not nil when the hook changed the call.
func (e *EngineImpl) hookChanges(cfg *Config, hc *hookedCall, out *hooks.Outcome) *toolResult {
	for _, said := range e.hookUpdates(cfg, out.Updates) {
		e.hookDid(cfg, hooks.PermissionRequest, hc.id, said)
	}
	if out.Input != nil {
		if input := hooks.NormalizeInput(hc.tool, out.Input); string(input) != string(hc.input) {
			return changedByHook(input)
		}
	}
	return nil
}

// changedByHook is the result of a permission check in which a
// PermissionRequest hook allowed the call with other arguments: they are
// checked again from the start (decidedCall).
func changedByHook(input json.RawMessage) *toolResult {
	r := errorResult("A PermissionRequest hook changed this call, which could not be started again.")
	r.redo = input
	return &r
}

// decidedCall checks a call and runs it. One that a PermissionRequest hook has
// changed is checked and run as if the model had made it so, once.
func (e *EngineImpl) decidedCall(ctx context.Context, cfg *Config, call *model.ToolCall, refused *toolResult, run func(context.Context) toolResult) (context.Context, toolResult) {
	for first := true; ; first = false {
		if refused == nil {
			if refused = cfg.Rules.refusesCall(call.Name); refused == nil {
				ctx, refused = e.permitCall(ctx, cfg, *call)
			}
		}
		var out toolResult
		if refused != nil {
			out = *refused
			out.refused = true
		} else {
			out = run(ctx)
		}
		if out.redo == nil || !first {
			return ctx, out
		}
		ctx, refused = e.redone(ctx, cfg, call, out.redo), nil
	}
}

// redone makes the call what the hook wants. Its yes is for that call; rules
// and critical checks still go first.
func (e *EngineImpl) redone(ctx context.Context, cfg *Config, call *model.ToolCall, input json.RawMessage) context.Context {
	hc, _ := ctx.Value(hookedCallKey{}).(hookedCall)
	hc.input, hc.decision, hc.asked, hc.redone = input, hooks.Allow, "", true
	decidedBy(ctx, "hook")
	call.Arguments = string(input)
	e.hookDid(cfg, hooks.PermissionRequest, call.ID, "changed the call to: "+commandPreview(call.Name, call.Arguments))
	return context.WithValue(ctx, hookedCallKey{}, hc)
}
