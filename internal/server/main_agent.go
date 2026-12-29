package server

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// A conversation can run as one of the agents of files (--agent, the setting
// agent). Its first task names it, the session keeps the name, and each turn
// reads the file anew: like a subagent's, it narrows the tools and the rules.
const (
	// mainAgentWas has the values that the definition replaced in the task's
	// metadata, as JSON. A turn made from this one starts from them.
	mainAgentWas = "main_agent_was"
	// agentTypesKey are the subagents it may start, a line each: Agent(a, b)
	// in its tools.
	agentTypesKey = "agent_types"
)

// mainAgent finds the definition name for the main conversation of task. The
// file of a repository counts only when the person trusts the repository.
func (e *Executor) mainAgent(task *core.Task, name string) (*agentdefs.Definition, error) {
	set := e.agents(task)
	def, err := set.Find(name)
	if err != nil {
		return nil, err
	}
	if def == nil { // a plugin's, without the plugin's name
		for i, d := range set.Definitions {
			if _, own, ok := strings.Cut(d.Name, ":"); ok && strings.EqualFold(own, name) {
				if def != nil {
					return nil, errs.Errorf("more than one plugin has an agent %s: write %s or %s", name, def.Name, d.Name)
				}
				def = &set.Definitions[i]
			}
		}
	}
	if def == nil {
		return nil, errs.Errorf("there is no agent %q. There are: %s", name, strings.Join(definitionNames(set.Definitions), ", "))
	}
	if x := e.srv.ext; def.Scope == agentdefs.ScopeProject && x != nil {
		if dir := folderOf(def.Added, x.projectDir(settingsDir(task))); !config.TrustedRepository(dir) {
			return nil, errs.Errorf("the agent %s is a file of this project, and that takes a git repository you trust. To look at it and trust it, run: %s", def.Name, config.TrustCommand(dir))
		}
	}
	return def, nil
}

// runAs puts the restrictions and instructions of the conversation's agent
// into a turn. An agent that is gone or cannot be read ends the turn: without
// it the turn could do more than the person chose.
func (e *Executor) runAs(ctx context.Context, task *core.Task, agent *core.Agent, session *core.Session) error {
	name := session.MainAgent
	want := task.Metadata[core.MetaMainAgent]
	first := name+want != "" && e.onlyTask(ctx, session.ID, task.ID)
	if name == "" && want != "" && first {
		name = want
		e.changeSession(ctx, session.ID, func(s *core.Session) { s.MainAgent = name })
		session.MainAgent = name
	}
	if name == "" {
		return nil
	}
	meta := maps.Clone(task.Metadata)
	if meta == nil {
		meta = map[string]string{}
	}
	was := map[string]string{}
	if raw := meta[mainAgentWas]; raw != "" && json.Unmarshal([]byte(raw), &was) == nil {
		for k, v := range was {
			if meta[k] = v; v == "" {
				delete(meta, k)
			}
		}
	}
	delete(meta, mainAgentWas)
	base := *task
	base.Metadata = meta
	file, err := e.mainAgent(&base, name)
	if err != nil {
		return err
	}
	d := &delegator{exec: e, parent: &base}
	child := *agent
	child.Labels = map[string]string{}
	def, err := d.define(ctx, &child, file, agent.Model)
	if err != nil {
		return err
	}
	next := maps.Clone(meta)
	def.forMain(next, file, first)
	was = map[string]string{}
	for k, v := range next {
		if meta[k] != v {
			was[k] = meta[k]
		}
	}
	raw, err := json.Marshal(was)
	if err != nil {
		return err
	}
	next[mainAgentWas] = string(raw)
	task.Metadata = next
	return nil
}

// forMain is restrict for the main conversation. Its model, effort and first
// mode are the client's to choose, and the person can change them; what the
// tools say holds. omitClaudeMd, maxTurns, autoCompactWindow and the time of the
// cache are for subagents.
func (c *childDefinition) forMain(meta map[string]string, file *agentdefs.Definition, first bool) {
	delete(c.meta, agentOmitKey)
	delete(c.meta, agentTurnsKey)
	delete(c.meta, agentWindowKey)
	delete(c.meta, agentCacheKey)
	delete(c.meta, agentColorKey)
	if !first {
		delete(c.meta, agentSkillsKey)
	}
	ceiling := c.ceiling
	c.ceiling, c.effort = "", ""
	c.onlyReads = c.readOnly // permissionMode: plan is the mode it starts in, which the person can leave
	c.restrict(meta, &core.ExecutionConfig{})
	if c.readOnly {
		if have := core.PermissionMode(meta[metaModeCeiling]); have != "" {
			ceiling = core.NarrowPermissionMode(have, ceiling)
		}
		meta[metaModeCeiling] = string(ceiling)
	}
	if len(file.Agents) > 0 {
		meta[agentTypesKey] = strings.Join(file.Agents, "\n")
	}
	if file.Prompt != "" && meta["system_prompt"] == "" { // as --system-prompt, which wins
		meta["system_prompt"] = file.Prompt
	}
}

// mayStart reports whether the conversation's agent may start a subagent of
// that name.
func mayStart(parent *core.Task, name string) bool {
	types := parent.Metadata[agentTypesKey]
	return types == "" || slices.ContainsFunc(strings.Split(types, "\n"), func(t string) bool { return strings.EqualFold(t, name) })
}

// MainAgent implements api.Extensions: what a client needs to start a
// conversation as an agent.
func (x *extensions) MainAgent(ctx context.Context, in *agentdefs.MainRequest) (*agentdefs.Main, error) {
	e := x.exec
	task := &core.Task{Metadata: in.Metadata}
	if task.Metadata == nil {
		task.Metadata = map[string]string{}
	}
	file, err := e.mainAgent(task, in.Name)
	if err != nil {
		return nil, err
	}
	d := &delegator{exec: e, parent: task}
	child := &core.Agent{Provider: in.Provider, Labels: map[string]string{}}
	def, err := d.define(ctx, child, file, in.Model)
	if err != nil {
		return nil, err
	}
	out := &agentdefs.Main{Name: file.Name, Path: file.Path, Effort: file.Effort, InitialPrompt: file.InitialPrompt, Warnings: def.warnings}
	if want := strings.ToLower(file.Model); want != "" && want != "inherit" {
		if m, p, problem := d.definitionModel(ctx, file, in.Model, in.Provider); problem == "" {
			out.Model, out.Provider = m, p
		} else {
			out.Warnings = append(out.Warnings, problem)
		}
	}
	want := file.PermissionMode
	if def.readOnly {
		want = core.PermPlan
	}
	if want != "" {
		out.PermissionMode = narrowMode(core.PermissionMode(firstNonEmpty(string(in.PermissionMode), string(core.PermAuto))), want, "")
	}
	return out, nil
}
