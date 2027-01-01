package runtime

import (
	"context"

	"github.com/jymchng/onlybash/internal/core"
)

// permitPerson decides about a tool that wants a person's yes for every call
// (ExternalTool.NeedsPerson). No mode, rule, hook, earlier answer or
// permission prompt tool gives it, as in Claude Code.
func (e *EngineImpl) permitPerson(ctx context.Context, cfg *Config, tool, detail string) *toolResult {
	if r := cfg.apart(permExternal, detail); r != nil {
		return r
	}
	r := e.askPerson(ctx, cfg, tool, detail)
	if r != nil {
		r.refused = true
	}
	e.endRefusedTurn(cfg, r)
	return r
}

func (e *EngineImpl) askPerson(ctx context.Context, cfg *Config, tool, detail string) *toolResult {
	if decision, rule := cfg.Rules.decide(tool, detail, cfg.Workspace); decision == ruleDeny {
		return cfg.Rules.deniedAnswer(tool, rule)
	}
	no := func(because string) *toolResult {
		r := errorResult("Every call of %s needs the user's own approval, and %s. It was not called. Tell the user what you needed.", tool, because)
		return &r
	}
	if effectiveMode(cfg) == core.PermDontAsk {
		return no("don't ask mode never asks")
	}
	// A PermissionRequest hook may refuse, never approve.
	if r, done := e.permissionHook(ctx, cfg, true, ""); done && r != nil {
		return r
	}
	switch {
	case promptToolName(cfg) != "":
		return no("a permission prompt tool cannot give it")
	case taskFlag(cfg, UnattendedKey):
		return no("nobody is asked in the background")
	}
	r, _ := e.askOnce(ctx, cfg, onceQuestion{
		action: tool, header: "Tool use", refuse: no,
		text: tool + " " + previewDetail(detail) + "\n\nThis tool asks for your approval of every call.",
	})
	return r
}

// deniedAnswer is the answer for a call that a deny rule names.
func (r *PermissionRules) deniedAnswer(tool, rule string) *toolResult {
	res := errorResult("Permission to use %s has been denied by the rule %q in %s. Do not try to get the same effect another way; tell the user what you needed.", tool, rule, r.source(rule))
	res.byRule(r, rule)
	return &res
}
