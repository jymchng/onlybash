package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/runtime"
)

// agentDefinitionKey is the task metadata naming the agent definition a run,
// or the subagent it descends from, was started with (PRD-066).
const agentDefinitionKey = "agent_definition"

// agentsKey is the task metadata with the definitions of --agents, as JSON.
const agentsKey = "agents"

// agentDefs reads the agent definition files that apply to a task: those of
// its settings folder, limited to its setting_sources; none with --bare. Those
// of --agents go before them, and count always.
func (e *Executor) agentDefs(task *core.Task) agentdefs.Set {
	if task == nil {
		return agentdefs.Set{}
	}
	own, x := agentdefs.ParseJSON(task.Metadata[agentsKey]), e.srv.ext
	if task.Metadata[safeModeKey] == "true" {
		return agentdefs.ParseJSON("")
	}
	if x == nil || !customized(task) {
		return own
	}
	dir := settingsDir(task)
	more := agentdefs.AddedRoots(x.added(x.projectDir(dir), task.Metadata))
	return own.Over(x.agentDefs(dir, task.Metadata["setting_sources"], taskFlag(task), append(more, x.pluginAgents(dir, task.Metadata["plugin_dirs"])...)...))
}

// agents are the definitions a task can start: its agent files, and behind
// them those that come with OnlyBash.
func (e *Executor) agents(task *core.Task) agentdefs.Set {
	return withBuiltin(e.agentDefs(task))
}

func withBuiltin(set agentdefs.Set) agentdefs.Set {
	if envvar.Truthy(envvar.NoExplorePlan) {
		return set
	}
	return set.Over(agentdefs.Builtin())
}

// pluginAgents are the agent files of the plugins that are on, a --plugin-dir
// folder in place of an installed plugin of its name.
func (x *extensions) pluginAgents(rawDir, pluginDirs string) []agentdefs.Root {
	if !x.localProjects {
		return nil
	}
	dir := x.projectDir(rawDir)
	var list []*plugins.Plugin
	if pluginDirs != "" {
		list, _ = config.DirPlugins(context.Background(), strings.Split(pluginDirs, "\n"), dir)
	}
	named := map[string]bool{}
	for _, p := range list {
		named[p.Name] = true
	}
	installed, _ := config.Plugins(dir)
	for _, p := range installed {
		if !named[p.Name] {
			list = append(list, p)
		}
	}
	return agentdefs.PluginRoots(list)
}

// agentDefs discovers the definitions for a project folder. extra adds
// folders after the person's and the project's: those of --add-dir, and those
// of plugins with a name prefix each (PRD-069).
func (x *extensions) agentDefs(dir, sources string, flag *config.Settings, extra ...agentdefs.Root) agentdefs.Set {
	if !x.localProjects {
		return agentdefs.Set{}
	}
	st, err := config.LoadSettings(flag)
	if err != nil {
		// The switch cannot be read: stay on the safe side of it.
		slog.Warn("agent definitions are off: settings cannot be read", "err", err)
		return agentdefs.Set{}
	}
	if st.AgentDefinitions != nil && !*st.AgentDefinitions {
		return agentdefs.Set{}
	}
	var roots []agentdefs.Root
	for _, r := range append(config.AgentRoots(x.projectDir(dir)), extra...) {
		if sources == "" || r.Scope == agentdefs.ScopePlugin || r.Scope == agentdefs.ScopeManaged || slices.ContainsFunc(strings.Split(sources, ","),
			func(s string) bool { return strings.TrimSpace(s) == string(r.Scope) }) {
			roots = append(roots, r)
		}
	}
	return agentdefs.Discover(roots)
}

// AgentDefinitions implements api.Extensions.
func (x *extensions) AgentDefinitions(_ context.Context, rawDir string, folders api.Folders) api.AgentDefinitionList {
	more := agentdefs.AddedRoots(x.added(x.projectDir(rawDir), addedOf(folders.Added)))
	set := withBuiltin(x.agentDefs(rawDir, "", nil, append(more, x.pluginAgents(rawDir, strings.Join(folders.Plugins, "\n"))...)...))
	out := api.AgentDefinitionList{Definitions: set.Definitions}
	if out.Definitions == nil {
		out.Definitions = []agentdefs.Definition{}
	}
	for _, p := range set.Problems {
		out.Problems = append(out.Problems, p.String())
	}
	return out
}

// childDefinition is what a definition does to one child, beyond its agent
// record. It takes away; what it adds is text and notes of its own.
type childDefinition struct {
	name       string
	path       string // the file
	tools      string // a line for agent_tools; "" adds none
	disallowed []string
	ceiling    core.PermissionMode // "" adds none
	readOnly   bool                // the ceiling is of its tools, not of permissionMode
	onlyReads  bool                // it asks for plan mode, or its tools only read
	effort     string
	isolation  string
	warnings   []string
	noModel    string            // why it does not run on the file's model
	meta       map[string]string // see agentFieldKeys
}

// define applies a definition to a new child's record and works out its
// restrictions.
func (d *delegator) define(ctx context.Context, child *core.Agent, file *agentdefs.Definition, parentModel string) (*childDefinition, error) {
	def := &childDefinition{
		name: file.Name, path: file.Path, disallowed: file.DisallowedTools, effort: file.Effort,
		isolation: file.Isolation, warnings: slices.Clone(file.Warnings),
	}
	tools, readOnly, warnings, err := agentTools(file, d.exec.engineOpts.FileTools)
	if err != nil {
		return nil, errs.Errorf("agent %s (%s): %w", file.Name, file.Path, err)
	}
	fields, own, more := d.fields(file)
	def.meta = fields
	if len(tools) > 0 { // no list: it has them
		tools = append(tools, own...)
	}
	def.tools = strings.Join(tools, ",")
	def.warnings = append(append(def.warnings, warnings...), more...)
	want := file.PermissionMode
	if readOnly {
		want = core.PermPlan
	}
	def.onlyReads = want == core.PermPlan
	if want != "" {
		def.ceiling = narrowMode(d.parentMode(), want, d.parent.Execution.ApprovalPolicy)
		def.readOnly = readOnly || file.Scope == agentdefs.ScopeBuiltin
	}

	child.Model, child.Provider, def.noModel = d.definitionModel(ctx, file, parentModel, child.Provider)
	child.Name = file.Name
	child.Description = file.Description
	child.SystemPrompt = file.Prompt
	child.Labels["definition"] = file.Name
	child.Labels["definition_source"] = file.Path
	for _, w := range def.warnings {
		slog.Warn("agent definition", "name", file.Name, "path", file.Path, "warning", w)
	}
	return def, nil
}

// restrict adds the definition's restrictions to those the child inherited.
func (c *childDefinition) restrict(meta map[string]string, exec *core.ExecutionConfig) {
	addLine := func(key, line string) {
		if have := meta[key]; have != "" {
			line = have + "\n" + line
		}
		meta[key] = line
	}
	meta[agentDefinitionKey] = c.name
	maps.Copy(meta, c.meta)
	if c.tools != "" {
		addLine(runtime.AgentToolsKey, c.tools)
	}
	for _, r := range c.disallowed {
		if !slices.Contains(strings.Split(meta["disallowed_tools"], "\n"), r) && !strings.ContainsAny(c.path, "\t\n") {
			addLine(disallowedFromKey, c.path+"\t"+r)
		}
		addLine("disallowed_tools", r)
	}
	if c.ceiling != "" {
		meta[metaModeCeiling] = string(c.ceiling)
		exec.PermissionMode = c.ceiling
	}
	if c.onlyReads {
		meta[onlyReadsKey] = "true"
	}
	if c.effort != "" {
		meta["effort"] = c.effort
	}
}

// parentMode is the permission mode in force for the parent now, its ceiling
// included.
func (d *delegator) parentMode() core.PermissionMode {
	return runPermissionMode(d.exec, d.parent, &core.Session{ID: d.parent.SessionID})
}

// narrowMode is the parent's mode or the one an agent file asks for,
// whichever allows less.
func narrowMode(parent, want core.PermissionMode, policy string) core.PermissionMode {
	switch {
	case parent == core.PermPlan || want == core.PermPlan:
		return core.PermPlan
	case parent == core.PermDontAsk || want == core.PermDontAsk:
		// dontAsk refuses what every mode but plan would ask about or run;
		// core's order, made for phases, places it above auto.
		return core.PermDontAsk
	case policy == core.ApprovalAlways && want == core.PermAcceptEdits:
		want = core.PermManual // acceptEdits would skip the approval of edits
	}
	return core.NarrowPermissionMode(parent, want)
}

// agentTools turns a definition's tool list into the tools to offer. Without
// file tools, which OnlyBash leaves out by default, an agent that may only
// read gets bash limited to read-only commands (readOnly).
func agentTools(def *agentdefs.Definition, fileTools bool) (tools []string, readOnly bool, warnings []string, err error) {
	if !fileTools && !readOnlyDefinition(def) {
		var edits []string
		for _, r := range def.DisallowedTools {
			if r == "edit" || r == "write" || r == "read" { // one with a path does, where a command names the file
				edits = append(edits, r)
			}
		}
		if len(edits) > 0 {
			warnings = append(warnings, fmt.Sprintf("disallowedTools %s does not limit bash commands; use permissionMode: plan for a read-only agent", strings.Join(edits, ", ")))
		}
	}
	if len(def.Tools) == 0 {
		return nil, false, warnings, nil
	}
	has := func(names ...string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return slices.Contains(def.Tools, n) })
	}
	var unknown []string
	known := false
	for _, n := range def.Tools {
		switch {
		case n == "grep" || n == "glob" || n == "ls":
			known = true // done with bash
			continue
		case runtime.IsBuiltinTool(n) || strings.HasPrefix(n, "mcp__"):
			known = true
		default:
			unknown = append(unknown, n)
		}
		tools = append(tools, n)
	}
	switch {
	case !known:
		return nil, false, nil, errs.Errorf("none of its tools exist here: %s", strings.Join(unknown, ", "))
	case has("bash"):
	case has("edit", "write") && !fileTools:
		return nil, false, nil, errors.New("its tools include Edit or Write but not Bash, and files are edited with bash here: add Bash to tools")
	case !has("edit", "write") && (has("grep", "glob", "ls") || has("read") && !fileTools):
		tools, readOnly = append(tools, "bash"), true
	}
	if len(unknown) > 0 {
		warnings = append(warnings, "unknown tools: "+strings.Join(unknown, ", "))
	}
	return tools, readOnly, warnings, nil
}

// readOnlyDefinition reports whether the definition cannot run commands that
// change something anyway.
func readOnlyDefinition(def *agentdefs.Definition) bool {
	if def.PermissionMode == core.PermPlan {
		return true
	}
	return len(def.Tools) > 0 && !slices.Contains(def.Tools, "bash")
}

// definitionModel is the model a defined child runs on: the file's ("inherit"
// is the parent's), else ONLYBASH_SUBAGENT_MODEL, else the parent's. Only a
// person's own file or their agentModels setting may choose another provider: a
// repository must not decide where code is sent.
func (d *delegator) definitionModel(ctx context.Context, def *agentdefs.Definition, parentModel, provider string) (model, prov, warning string) {
	if def.Scope == agentdefs.ScopeBuiltin {
		return d.builtinModel(ctx, def.Name, parentModel, provider), provider, ""
	}
	next := subagentModel(parentModel)
	want, trusted := def.Model, def.Trusted()
	switch {
	case want == "":
		return next, provider, ""
	case strings.EqualFold(want, "inherit"):
		return parentModel, provider, ""
	}
	skip := func(why string) (string, string, string) {
		return next, provider, fmt.Sprintf("model %q %s; using %s", def.Model, why, firstNonEmpty(next, "the default model"))
	}
	cfg := d.exec.srv.settings()
	if cfg == nil {
		return skip("cannot be looked up")
	}
	st, err := config.LoadSettings(taskFlag(d.parent))
	if err != nil {
		return skip("cannot be looked up: " + err.Error())
	}
	model, prov, why := namedModel(cfg, st, want, trusted, provider)
	if ps := d.exec.srv.providers; why == noSuchModel && ps != nil {
		if id := ps.offered(ctx, cfg, provider, want); id != "" {
			model, prov, why = id, provider, ""
		}
	}
	if why != "" {
		return skip(why)
	}
	if len(st.AllowedModels([]string{model})) == 0 {
		return skip("is not in availableModels")
	}
	return model, prov, ""
}

// builtinModel is the parent's model; Explore, which reads much and decides
// little, runs on the newest Opus when the parent runs on Fable.
func (d *delegator) builtinModel(ctx context.Context, name, parentModel, provider string) string {
	cfg, ps := d.exec.srv.settings(), d.exec.srv.providers
	if family, _ := model.ClaudeVersion(parentModel); name != agentdefs.Explore || !strings.EqualFold(family, "fable") || cfg == nil || ps == nil {
		return parentModel
	}
	opus := ps.offered(ctx, cfg, provider, "opus")
	if st, err := config.LoadSettings(taskFlag(d.parent)); opus == "" || err != nil || len(st.AllowedModels([]string{opus})) == 0 {
		return parentModel
	}
	return opus
}

const noSuchModel = "is not in the /model list, not provider/model, and has no entry in the setting agentModels"

// namedModel reads the model that a file asks for: an entry of agentModels, or
// provider/model. why says what is wrong with it. Only one that is trusted may
// name another provider than the conversation's.
func namedModel(cfg *config.Config, st *config.Settings, want string, trusted bool, provider string) (model, prov, why string) {
	mapped := false
	if to := strings.TrimSpace(st.AgentModels[want]); to != "" {
		want, trusted, mapped = to, true, true
	}
	name, rest, _ := strings.Cut(want, "/")
	key, _, isProvider := cfg.LookupProvider(name)
	isProvider = isProvider && rest != ""
	own, _, _ := cfg.LookupProvider(firstNonEmpty(provider, cfg.Provider))
	switch {
	case isProvider && key == own:
		return rest, provider, ""
	case isProvider && !trusted:
		return "", "", "names a provider other than the conversation's, which only your own files may do"
	case isProvider && !cfg.Configured(key):
		return "", "", "names a provider that is not configured"
	case isProvider:
		return rest, key, ""
	case !mapped:
		return "", "", noSuchModel
	}
	return want, provider, ""
}
