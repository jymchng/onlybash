package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
)

// spawnToolName starts a conversation of its own, which works on without the
// person: starting one is an action like others.
const spawnToolName = "spawn_session"

// permitSpawn decides whether the session of a settled request may start. The
// deny rules were asked before (permitCall), and an ask rule is in ctx.
func (e *EngineImpl) permitSpawn(ctx context.Context, cfg *Config, req *SpawnRequest) *toolResult {
	return e.spawnAsks(ctx, cfg, spawnDetail(req), req.Host != "")
}

// spawnAsks is permitSpawn for what the person or the judge gets to read.
func (e *EngineImpl) spawnAsks(ctx context.Context, cfg *Config, detail string, away bool) *toolResult {
	hc, _ := ctx.Value(hookedCallKey{}).(hookedCall)
	mode, ruled := effectiveMode(cfg), hc.decision == hooks.Ask
	d, rule := cfg.Rules.decide(spawnToolName, "", cfg.Workspace)
	if d == ruleAsk {
		ruled, hc.asked = true, cfg.Rules.asks(ctx, d, rule)
	}
	allowed := hookedRule(ctx, d) == ruleAllow
	var r *toolResult
	switch {
	case d == ruleDeny:
		r = cfg.Rules.deniedAnswer(spawnToolName, rule)
	case mode == core.PermBypass && (!ruled || hc.asked == ""):
		return nil
	case ruled:
		r = e.ask(ctx, cfg, permCall, spawnToolName, detail, true, hc.asked)
	case mode == core.PermAuto:
		r = e.autoJudge(ctx, cfg, permCall, spawnToolName, detail, false)
	case allowed, mode == core.PermPlan && !away: // it plans, too
		return nil
	default:
		r = e.ask(ctx, cfg, permCall, spawnToolName, detail, false, "")
	}
	if r != nil {
		r.refused = true
	}
	e.endRefusedTurn(cfg, r)
	return r
}

// spawnDetail is all that a person has to know of the session: where, how and
// for what.
func spawnDetail(req *SpawnRequest) string {
	var b strings.Builder
	line := func(name, value string) {
		if value != "" {
			fmt.Fprintf(&b, "%s: %s\n", name, visibleCommand(strings.Join(strings.Fields(value), " ")))
		}
	}
	folder := req.ProjectDir
	if w := req.Workspace; w != nil {
		switch {
		case w.Git != nil && w.Git.FromLocal:
			folder = "a copy of this project's last commit"
			if w.Git.IncludeUncommitted {
				folder = "a copy of this project, with what is not committed"
			}
		case w.Git != nil:
			folder = "a clone of " + w.Git.URL
		case w.Dir != "":
			folder = w.Dir
		}
	}
	if folder == "" && req.Host != "" {
		folder = "its usual one"
	}
	mode := req.PermissionMode
	if mode == "" {
		mode = "the other computer's own"
	}
	if req.Wanted != "" {
		mode += " (the agent asked for " + string(req.Wanted) + ")"
	}
	b.WriteString("\n")
	line("On", req.Host)
	line("Folder", folder)
	if req.Isolation == "worktree" {
		line("Git worktree", "its own")
	}
	line("Permission mode", mode)
	line("Name", req.Name)
	b.WriteString("Prompt: " + visibleCommand(req.Prompt))
	return b.String()
}

// narrowerMode tells the model and the person that the session is not in the
// mode that the call named.
func narrowerMode(wanted, got core.PermissionMode) string {
	return fmt.Sprintf("in %s mode, not %s: a session is never looser than the conversation that starts it", got, wanted)
}
