package server

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/runtime"
)

// effortOwnKey ("true") marks a subagent's task whose effort was chosen for
// it: the agents it starts have it too, on any model.
const effortOwnKey = "effort_own"

// setEffort settles a new subagent's reasoning effort, as Claude Code does, by
// the first of: ONLYBASH_EFFORT_LEVEL, the call, the agent file or skill (in
// meta already), what was chosen for the parent or by a skill for its turn,
// ONLYBASH_SUBAGENT_EFFORT, and the conversation's level if the model is the
// same. Another model runs at its own default.
func (d *delegator) setEffort(ctx context.Context, meta map[string]string, opts *runtime.DelegationOptions, child *core.Agent) {
	parent := d.parent.Metadata
	put := func(level string) {
		delete(meta, "effort")
		if level != "" {
			meta["effort"] = level
		}
	}
	if parent[runtime.EffortFixedKey] == "true" {
		put(parent["effort"])
		meta[runtime.EffortFixedKey] = "true"
		return
	}
	own := firstNonEmpty(opts.Effort, meta["effort"], opts.TurnEffort)
	if own == "" && parent[effortOwnKey] == "true" {
		own = parent["effort"]
	}
	if own != "" {
		put(own)
		meta[effortOwnKey] = "true"
		return
	}
	if level := strings.ToLower(envvar.Get(envvar.SubagentEffort)); level != "" && opts.Skill == nil && opts.Teammate == "" {
		if slices.Contains(config.EffortLevels, level) {
			put(level)
			return
		}
		slog.Warn("no such effort level", "variable", envvar.SubagentEffort, "value", level)
	}
	if d.onParentsModel(ctx, firstNonEmpty(meta[metaPhaseModel], child.Model), child.Provider) {
		put(parent["effort"])
	}
}

// onParentsModel reports whether model of provider is what the parent runs on.
func (d *delegator) onParentsModel(ctx context.Context, model, provider string) bool {
	agent, err := d.exec.srv.Store.GetAgent(ctx, d.parent.AgentID)
	if err != nil {
		return false
	}
	var session *core.Session
	if d.parent.SessionID != "" {
		session, _ = d.exec.srv.Store.GetSession(ctx, d.parent.SessionID)
	}
	m, p := effectiveModel(session, agent)
	return firstNonEmpty(d.parent.Metadata[metaPhaseModel], m) == model && p == provider
}
