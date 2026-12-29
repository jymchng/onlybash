package server

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// childFor is resolveChild with the model of this call: the one it names, else
// what resolveChild chose (the agent file's, ONLYBASH_SUBAGENT_MODEL, the
// parent's). ONLYBASH_SUBAGENT_MODEL_FORCE goes before all of them. The model
// is on the agent's record, so whatever resumes the child finds it there.
func (d *delegator) childFor(ctx context.Context, ref, input string, opts *runtime.DelegationOptions) (child *core.Agent, def *childDefinition, warning string, err error) {
	child, def, alike, err := d.resolveChild(ctx, ref, input)
	if err != nil {
		return nil, nil, "", err
	}
	if def != nil {
		warning = def.noModel
	}
	forced := envvar.Truthy(envvar.SubagentModelForce)
	if forced && def != nil && def.path == "" && subagentModel("") == "" {
		forced = false // Explore and Plan choose as without it
		opts.Model = ""
	}
	if forced || opts.Model != "" {
		_, m, provider, err := d.parentModel(ctx)
		if err != nil {
			return nil, nil, "", err
		}
		if forced {
			m, warning = subagentModel(m), ""
		} else {
			m, provider, warning = d.callModel(ctx, opts.Model, m, provider)
		}
		if alike == nil && (m != child.Model || provider != child.Provider) {
			// Somebody's own agent, or one that others use: a copy of it.
			c := *child
			c.ID, c.Version, c.CreatedAt, c.UpdatedAt = core.NewID(core.PrefixAgent), 1, core.Now(), core.Now()
			c.Labels = maps.Clone(c.Labels)
			if c.Labels == nil {
				c.Labels = map[string]string{}
			}
			delete(c.Labels, "created_by")
			maps.Copy(c.Labels, map[string]string{"delegated": "true", "parent": d.parent.AgentID, "auto": "true", "auto_kind": "subagent"})
			child, alike = &c, []*core.Agent{}
		}
		child.Model, child.Provider = m, provider
	}
	if warning != "" {
		slog.Warn("model of a subagent", "name", child.Name, "warning", warning)
	}
	if alike == nil {
		return child, def, warning, nil // it is in the store
	}
	if def == nil {
		if i := slices.IndexFunc(alike, func(a *core.Agent) bool { return reusable(a, child) }); i >= 0 {
			return alike[i], nil, warning, nil
		}
	}
	if err := d.exec.srv.Store.CreateAgent(ctx, child); err != nil {
		return nil, nil, "", errs.Errorf("create child agent: %w", err)
	}
	slog.Info("spawned subagent", "agent_id", child.ID, "name", child.Name, "parent", d.parent.AgentID, "task", d.parent.ID)
	return child, def, warning, nil
}

// parentModel is the parent's agent, and the model and provider it runs on: a
// /model choice stored on the session counts, so switching the session
// switches its subagents too.
func (d *delegator) parentModel(ctx context.Context) (parent *core.Agent, model, provider string, err error) {
	parent, err = d.exec.srv.Store.GetAgent(ctx, d.parent.AgentID)
	if err != nil {
		return nil, "", "", errs.Errorf("resolve parent agent: %w", err)
	}
	var sess *core.Session
	if d.parent.SessionID != "" {
		sess, _ = d.exec.srv.Store.GetSession(ctx, d.parent.SessionID)
	}
	model, provider = effectiveModel(sess, parent)
	return parent, model, provider, nil
}

// callModel is the model that a call or a workflow's script asks for. Neither
// is trusted with another provider than the conversation's. A family's name is
// the parent's own version if the parent is of that family, as in Claude Code.
func (d *delegator) callModel(ctx context.Context, want, parent, provider string) (id, prov, warning string) {
	if family, _ := model.ClaudeVersion(parent); family != "" && strings.EqualFold(family, want) {
		if st, err := config.LoadSettings(taskFlag(d.parent)); err == nil && st.AgentModels[want] == "" {
			return parent, provider, ""
		}
	}
	return d.definitionModel(ctx, &agentdefs.Definition{Model: want}, parent, provider)
}

// subagentModel is ONLYBASH_SUBAGENT_MODEL, else parent.
func subagentModel(parent string) string {
	if m := envvar.Get(envvar.SubagentModel); m != "" && !strings.EqualFold(m, "inherit") {
		return m
	}
	return parent
}

// Place implements runtime.Placer, as Claude Code's limit does it: a place for
// each subagent of the conversation, nested ones too, but none for the agents
// of workflows and for teammates. With ultracode there is no limit.
func (d *delegator) Place(ctx context.Context) (leave func(), err error) {
	if d.parent.Metadata[scriptKey] != "" {
		return func() {}, nil
	}
	limit := maxSubagents()
	if d.parent.Metadata[runtime.UltracodeKey] == "true" {
		limit = 0 // the person asked for large runs
	}
	if leave = d.exec.place(d.main(ctx), limit); leave == nil {
		return nil, errs.Errorf("Concurrent subagent limit reached: %d are at work in this conversation, so this one was not started. Start it again when one of them has finished; you are told of each. The user can change the limit with %s", limit, envvar.MaxSubagents)
	}
	return leave, nil
}

// main is the conversation that the parent works for.
func (d *delegator) main(ctx context.Context) string {
	return conversationID(ctx, d.exec.srv.Store, d.parent.SessionID, d.parent)
}

// place counts one more subagent at work for a conversation, until the
// returned function is called. That is nil when limit are at work; 0 is none.
func (e *Executor) place(conversation string, limit int) (leave func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if limit > 0 && e.places[conversation] >= limit {
		return nil
	}
	e.places[conversation]++
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.places[conversation]--; e.places[conversation] <= 0 {
			delete(e.places, conversation)
		}
	}
}

// maxSubagents is ONLYBASH_MAX_CONCURRENT_SUBAGENTS, else what the memory allows.
func maxSubagents() int {
	if n, ok := envvar.Digits(envvar.MaxSubagents); ok && n > 0 {
		return n
	}
	return subagentsFor(totalMemory())
}

// subagentsFor is Claude Code's limit for a machine with so many bytes of
// memory; 0 is not known.
func subagentsFor(memory uint64) int {
	if memory > 0 && memory <= 4<<30 {
		return 32
	}
	return 64
}
