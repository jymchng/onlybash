package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lsp"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/workflow/saved"
)

// ProjectDirKey is the task metadata key a client sets to its working
// directory, so runs get that project's skills and MCP servers. Delegated
// children inherit it.
const ProjectDirKey = "project_dir"

// extensions gives runs their skills and MCP tools.
type extensions struct {
	mcp *mcp.Manager
	lsp *lsp.Manager
	// localProjects honours a client's project_dir. Only the per-user
	// daemon sets it: there the client is the user on the same machine. A
	// shared server must not read paths its callers name.
	localProjects bool
	// indexer finds projects' scoped instruction files (PRD-067).
	indexer *memory.Indexer
	// session finds a conversation.
	session func(ctx context.Context, id string) (*core.Session, error)
	// exec runs the tasks.
	exec *Executor
}

func newExtensions(version string, localProjects bool) *extensions {
	return &extensions{mcp: &mcp.Manager{ClientVersion: version}, lsp: &lsp.Manager{}, localProjects: localProjects, indexer: memory.NewIndexer()}
}

// projectDir validates a client-supplied project directory.
func (x *extensions) projectDir(dir string) string {
	if !x.localProjects || dir == "" || !filepath.IsAbs(dir) {
		return ""
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return ""
	}
	return filepath.Clean(dir)
}

// skills are what a run in projectDir can use. md is the task's
// metadata: the folders of --add-dir and --setting-sources.
func (x *extensions) skills(projectDir string, flag *config.Settings, md map[string]string) ([]skills.Skill, []error) {
	found, problems := skills.Discover(skillRoots(projectDir, md[sourcesKey]))
	if !config.PluginOnly(config.LockSkills) {
		more, unread := skills.WithAdded(found, x.added(projectDir, md))
		found, problems = more, append(problems, unread...)
	}
	on, bad := config.Plugins(projectDir)
	found, problems = append(found, config.PluginSkills(on)...), append(problems, bad...)
	// The user's /skills choices (skillOverrides) shape what runs see.
	overrides, err := config.SkillOverrides(projectDir, flag)
	if err != nil {
		// Which of them are switched off is not known.
		return nil, append(problems, errs.Errorf("no skills are offered: %w", err))
	}
	found = skills.ApplyOverrides(found, overrides)
	found = withWorkflows(found, x.offeredWorkflows(projectDir, md[sourcesKey], on, flag))
	if config.BundledSkillsOff(projectDir, flag) {
		return found, problems
	}
	return skills.WithBundled(x.bundledModes(found, projectDir, overrides, flag), overrides), problems
}

// bundledModes says what skillOverrides makes of the workflow that comes with
// OnlyBash, and lists it also when it is off, so that /skills can turn it on.
func (x *extensions) bundledModes(list []skills.Skill, projectDir string, overrides map[string]string, flag *config.Settings) []skills.Skill {
	w := saved.DeepResearch()
	mode := overrides[w.Name]
	if on, err := config.ReadSwitches(projectDir, nil, flag); mode == skills.ModeOff && err == nil && on.Workflows && on.WebTools {
		list = withWorkflows(list, []saved.Workflow{w})
	}
	for i := range list {
		if s := &list[i]; s.Name == w.Name && s.Scope == skills.ScopeBundled && skills.ValidMode(mode) {
			s.Mode = mode
		}
	}
	return list
}

// workflows are the saved workflow scripts of the person and of the project,
// where the sources have them.
func (x *extensions) workflows(projectDir, sources string) ([]saved.Workflow, []error) {
	if !x.localProjects {
		return nil, nil
	}
	var own, project []string
	if sourceCounts(sources, config.SourceUser) {
		home, _ := os.UserHomeDir()
		own = []string{config.Home(), filepath.Join(home, ".claude")}
	}
	if sourceCounts(sources, config.SourceProject) {
		project = config.ProjectFolders(projectDir)
	}
	return saved.Discover(own, project)
}

// pluginWorkflows are the scripts of plugins.
func pluginWorkflows(list []*plugins.Plugin) (found []saved.Workflow) {
	for _, p := range list {
		of, problems := saved.OfPlugin(p.Name, p.Root, p.Workflows)
		for _, err := range problems {
			slog.Warn("a workflow of a plugin is not offered", "err", err)
		}
		found = append(found, of...)
	}
	return found
}

// runWorkflows are the workflows of a run: the saved ones, those of its
// plugins, and those that come with OnlyBash.
func (x *extensions) runWorkflows(ctx context.Context, rawDir string, md map[string]string, on config.Switches) []saved.Workflow {
	dir := x.projectDir(rawDir)
	flag := taskFlag(&core.Task{Metadata: md})
	found, _ := x.workflows(dir, md[sourcesKey])
	if md[safeModeKey] != "true" {
		found = append(found, pluginWorkflows(x.pluginsOf(ctx, dir, md))...)
	}
	return withBundledWorkflows(found, dir, on, flag)
}

// withBundledWorkflows adds what comes with OnlyBash, unless the person has a
// workflow of that name or switched it off.
func withBundledWorkflows(found []saved.Workflow, dir string, on config.Switches, flag *config.Settings) []saved.Workflow {
	w := saved.DeepResearch()
	_, own := saved.Find(found, w.Name)
	if own || !on.WebTools || config.BundledSkillsOff(dir, flag) {
		return found
	}
	if off, err := config.SkillOverrides(dir, flag); err != nil || off[w.Name] == skills.ModeOff {
		return found
	}
	return append(found, w)
}

// saveWorkflowsIn are the project's and the person's folder for a new one.
func (x *extensions) saveWorkflowsIn(projectDir string) (in [2]string) {
	if !x.localProjects {
		return in
	}
	in[0] = saved.ProjectFolder(config.ProjectFolders(projectDir))
	if home, err := os.UserHomeDir(); err == nil {
		in[1] = filepath.Join(home, ".claude", "workflows")
	}
	return in
}

func (x *extensions) offeredWorkflows(projectDir, sources string, plugged []*plugins.Plugin, flag *config.Settings) []saved.Workflow {
	on, err := config.ReadSwitches(projectDir, nil, flag)
	if err != nil || !on.Workflows {
		return nil
	}
	found, _ := x.workflows(projectDir, sources)
	return withBundledWorkflows(append(found, pluginWorkflows(plugged)...), projectDir, on, flag)
}

// withWorkflows adds a command for each saved workflow. A skill of the same
// name goes first.
func withWorkflows(list []skills.Skill, all []saved.Workflow) []skills.Skill {
	for _, w := range all {
		if _, taken := skills.Find(list, w.Name); taken {
			continue
		}
		sk := skills.Skill{Name: w.Name, Description: w.Description, Scope: skills.ScopeUser, Plugin: w.Plugin,
			UserInvocable: true, ArgumentHint: "[input]", Workflow: true}
		if w.Bundled {
			sk.Scope, sk.ArgumentHint = skills.ScopeBundled, "[small:] QUESTION"
		} else {
			sk.File, sk.Dir, sk.Source = w.File, filepath.Dir(w.File), filepath.Dir(w.File)
		}
		switch {
		case w.Project != "":
			sk.Scope = skills.ScopeProject
		case w.Plugin != "":
			sk.Scope = skills.ScopePlugin
		}
		list = append(list, sk)
	}
	return list
}

// serverDir is where stdio MCP servers run: the project, else home.
func serverDir(projectDir string) string {
	if projectDir != "" {
		return projectDir
	}
	home, _ := os.UserHomeDir()
	return home
}

// forRun returns the skills and MCP tools for a run. Failures never stop
// the run: a broken skill or server is simply absent, and the statuses say why.
// The last result is that of mcp.Manager.Soon.
// own are the servers of the run's agent.
func (x *extensions) forRun(ctx context.Context, rawDir string, md map[string]string, own ...mcp.Entry) ([]skills.Skill, []runtime.ExternalTool, []mcp.Status, func() bool) {
	dir := x.projectDir(rawDir)
	flag := taskFlag(&core.Task{Metadata: md})
	found, _ := x.skills(dir, flag, md)
	entries := runEntries(dir, md)
	found, entries = x.withPluginDirs(ctx, dir, md, found, entries)
	if entries = withOwn(entries, own); len(entries) == 0 {
		return found, nil, nil, nil
	}
	if flag != nil && len(flag.Env) > 0 {
		entries = withEnv(entries, flag.Env)
	}
	config.BlockMCP(dir, entries, flag) // those of --mcp-config and --plugin-dir too
	bound, statuses, arrived := x.mcp.Soon(mcp.WithRoots(ctx, rootsFor(dir, md)), entries, serverDir(dir), x.mcp.Patience(md[InteractiveKey] == "true"))
	for i := range serverSkills(dir, flag, statuses) {
		for _, sk := range statuses[i].Skills {
			if _, taken := skills.Find(found, sk.Name); !taken { // a plugin's goes first
				found = append(found, sk)
			}
		}
	}
	tools := make([]runtime.ExternalTool, 0, len(bound))
	for _, b := range bound {
		b := b
		params := b.Tool.InputSchema
		if params == nil {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		desc := b.Tool.Description
		if desc == "" {
			desc = b.Tool.Title
		}
		desc += " (MCP server " + b.Server + ")"
		tools = append(tools, runtime.ExternalTool{
			Schema: model.ToolSchema{Name: b.Name, Description: desc, Parameters: params, Strict: strictTool(b.Tool.StrictSchema, desc), OpenAI: strictTool(b.Tool.OpenAISchema, desc)},
			Server: b.Server, Source: sourceOf(entries, own, b.Server), Tool: b.Tool.Name, OnDemand: b.Loading == mcp.LoadOnDemand, MayDefer: b.Loading == "", Ambiguous: b.Ambiguous, MaxResult: b.Tool.MaxResultSize(), NeedsPerson: b.Tool.NeedsPerson(),
			Call: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
				res, err := b.Call(ctx, args)
				if err != nil {
					return "", false, err
				}
				for _, c := range res.Content {
					if c.Type != "image" {
						continue
					}
					if data, err := base64.StdEncoding.DecodeString(c.Data); err == nil {
						runtime.ShowPicture(ctx, data)
					}
				}
				return res.Text(), res.IsError, nil
			},
			ReadOnly: b.Tool.Hints.ReadOnly,
		})
	}
	return found, tools, statuses, arrived
}

// strictTool is an MCP tool for an API that checks the schemas, nil if it goes
// there as it is.
func strictTool(of func() (map[string]any, string, error), desc string) *model.StrictTool {
	schema, note, err := of()
	if err != nil {
		return &model.StrictTool{Refused: true}
	}
	if schema == nil {
		return nil
	}
	if note != "" {
		desc = note + " " + desc
	}
	return &model.StrictTool{Description: desc, Parameters: schema}
}

// pluginParts are the language servers of the plugins a run has, and the folders
// of their programs: none in a repository that is not trusted.
func (x *extensions) pluginParts(ctx context.Context, rawDir string, md map[string]string) (out *runtime.Languages, bins []string) {
	dir := x.projectDir(rawDir)
	if dir == "" || md["bare"] == "true" || md[safeModeKey] == "true" {
		return nil, nil
	}
	out = &runtime.Languages{Manager: x.lsp}
	trusted := !config.UntrustedRepository(dir)
	for _, p := range x.pluginsOf(ctx, dir, md) {
		out.Servers = append(out.Servers, p.Languages...)
		if trusted && len(p.Programs) > 0 {
			bins = append(bins, p.Bin())
		}
	}
	return out, bins
}

// pluginsOf are the plugins that are on for a run, those of --plugin-dir in
// the place of installed ones of the same name.
func (x *extensions) pluginsOf(ctx context.Context, dir string, md map[string]string) []*plugins.Plugin {
	on, _ := config.Plugins(dir)
	if md["plugin_dirs"] != "" && x.localProjects {
		dirs, _ := config.DirPlugins(ctx, strings.Split(md["plugin_dirs"], "\n"), dir)
		for _, p := range dirs {
			on = slices.DeleteFunc(on, func(o *plugins.Plugin) bool { return o.Name == p.Name })
			on = append(on, p)
		}
	}
	return on
}

// rootsFor are the folders that MCP servers are told about when they ask: the
// project's and those added to it. The latest run or list decides.
func rootsFor(dir string, md map[string]string) []string {
	roots := []string{}
	if dir == "" {
		return roots
	}
	roots = append(roots, dir)
	task := &core.Task{Metadata: md}
	if perms, err := taskPermissionSettings(task); err == nil && perms != nil {
		for _, d := range taskExtraDirs(task, perms) {
			if !slices.Contains(roots, d) {
				roots = append(roots, d)
			}
		}
	}
	return roots
}

// withEnv gives the servers the variables of --settings, for ${NAME} in
// their definitions too. A server with other variables is another process.
func withEnv(entries []mcp.Entry, env map[string]string) []mcp.Entry {
	out := slices.Clone(entries)
	for i := range out {
		c := &out[i].Config
		*c, _ = c.Expanded(func(name string) (string, bool) {
			if v, ok := env[name]; ok {
				return v, true
			}
			return os.LookupEnv(name)
		})
		all := maps.Clone(env)
		maps.Copy(all, c.Env)
		c.Env = all
	}
	return out
}

// connections says of each server of a run whether it is there.
func connections(list []mcp.Status) (out []runtime.MCPServer) {
	for i := range list {
		if s := &list[i]; s.State == mcp.StateConnected || s.State == mcp.StateFailed {
			out = append(out, runtime.MCPServer{Name: mcp.SafeName(s.Name), Missing: s.Why, LeftOut: s.LeftOut})
		} else if s.State == mcp.StateStarting {
			out = append(out, runtime.MCPServer{Name: mcp.SafeName(s.Name), Starting: true})
		} else if s.State == mcp.StateNeedsApproval {
			out = append(out, runtime.MCPServer{Name: mcp.SafeName(s.Name), Missing: "it waits for the user's approval"})
		}
	}
	return out
}

func liveServers(list []mcp.Status) (out []*mcp.Live) {
	for i := range list {
		if l := list[i].Live; l != nil {
			out = append(out, l)
		}
	}
	return out
}

// withPluginDirs adds the plugins given with --plugin-dir. Such a folder is
// read as it is, for a plugin under development, and hides an installed
// plugin of the same name. Like project_dir, it is honoured only from the
// person's own machine.
func (x *extensions) withPluginDirs(ctx context.Context, dir string, md map[string]string, found []skills.Skill, entries []mcp.Entry) ([]skills.Skill, []mcp.Entry) {
	if md["plugin_dirs"] == "" || !x.localProjects {
		return found, entries
	}
	list, _ := config.DirPlugins(ctx, strings.Split(md["plugin_dirs"], "\n"), dir)
	for _, p := range list {
		keptSkills := found[:0:0]
		for _, s := range found {
			if s.Plugin != p.Name {
				keptSkills = append(keptSkills, s)
			}
		}
		found = append(keptSkills, config.PluginSkills([]*plugins.Plugin{p})...)
		if on, err := config.ReadSwitches(dir, nil, taskFlag(&core.Task{Metadata: md})); err == nil && on.Workflows {
			found = withWorkflows(found, pluginWorkflows([]*plugins.Plugin{p}))
		}
		kept := entries[:0:0]
		for _, e := range entries {
			if e.Scope != mcp.ScopePlugin || !strings.HasPrefix(e.Name, "plugin:"+p.Name+":") {
				kept = append(kept, e)
			}
		}
		entries = kept
		if md["strict_mcp_config"] != "true" {
			theirs := config.PluginServers([]*plugins.Plugin{p})
			config.TurnOffMCP(dir, theirs, taskFlag(&core.Task{Metadata: md}))
			entries = append(entries, theirs...)
		}
	}
	return found, entries
}

// Skills implements api.Extensions.
func (x *extensions) Skills(ctx context.Context, rawDir, session string, more api.Folders) api.SkillList {
	dir := x.projectDir(rawDir)
	found, problems := x.skills(dir, nil, listFor(more))
	found, _ = x.withPluginDirs(ctx, dir, map[string]string{"plugin_dirs": strings.Join(more.Plugins, "\n")}, found, nil)
	if session != "" && x.session != nil {
		if s, err := x.session(ctx, session); err == nil && len(s.SkillFolders) > 0 {
			if b := x.skillsBelow(dir, more.Sources, found, nil, s.SkillFolders); b != nil {
				found, problems = append(found, b.all...), append(problems, b.problems...)
			}
		}
	}
	if sourceCounts(more.Sources, config.SourceProject) {
		if err := config.SkillsWaiting(ctx, dir); err != nil {
			problems = append(problems, err)
		}
	}
	out := api.SkillList{Skills: found, Locked: config.PluginOnly(config.LockSkills), Uses: x.skillUses()}
	if out.Skills == nil {
		out.Skills = []skills.Skill{}
	}
	for _, p := range problems {
		out.Problems = append(out.Problems, p.Error())
	}
	return out
}

// MCP implements api.Extensions: it connects every startable server, so the
// states are live. One that is slow is StateStarting: ask again.
func (x *extensions) MCP(ctx context.Context, rawDir, reconnect string, pluginDirs []string) api.MCPList {
	dir := x.projectDir(rawDir)
	entries, err := config.MCPList(dir)
	if err != nil {
		return api.MCPList{Servers: []mcp.Status{}, Error: err.Error()}
	}
	if len(pluginDirs) > 0 {
		_, entries = x.withPluginDirs(ctx, dir, map[string]string{"plugin_dirs": strings.Join(pluginDirs, "\n")}, nil, entries)
		config.BlockMCP(dir, entries)
	}
	if reconnect != "" {
		x.mcp.Reconnect(entries, reconnect, serverDir(dir))
	}
	_, statuses, _ := x.mcp.Soon(mcp.WithRoots(ctx, rootsFor(dir, map[string]string{ProjectDirKey: dir})), entries, serverDir(dir), x.mcp.Patience(true))
	if serverSkills(dir, nil, statuses); statuses == nil {
		statuses = []mcp.Status{}
	}
	return api.MCPList{Servers: statuses}
}

// serverSkills applies the person's /skills choices to those of the servers.
// When they cannot be read no skill is offered, as with the person's own.
func serverSkills(dir string, flag *config.Settings, list []mcp.Status) []mcp.Status {
	overrides, err := config.SkillOverrides(dir, flag)
	locked := config.PluginOnly(config.LockSkills)
	for i := range list {
		if err != nil || locked && !list[i].Managed && list[i].Scope != mcp.ScopePlugin {
			list[i].Skills = nil
		} else if len(list[i].Skills) > 0 {
			list[i].Skills = skills.ApplyOverrides(list[i].Skills, overrides)
		}
	}
	return list
}

func (x *extensions) close() error {
	x.lsp.Close()
	return x.mcp.Close()
}

func sortedKeys(m map[string]mcp.ServerConfig) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// runEntries is the MCP servers for a run: the configured ones (none under
// strict_mcp_config) and the task's mcp_config servers (--mcp-config),
// which win over same-named ones.
func runEntries(dir string, md map[string]string) []mcp.Entry {
	var entries []mcp.Entry
	if md["strict_mcp_config"] != "true" {
		entries, _ = config.MCPEntries(dir, taskFlag(&core.Task{Metadata: md}))
	}
	raw := md["mcp_config"]
	if raw == "" {
		return entries
	}
	var extra map[string]mcp.ServerConfig
	if json.Unmarshal([]byte(raw), &extra) != nil {
		return entries
	}
	kept := entries[:0]
	for _, e := range entries {
		if _, dup := extra[e.Name]; !dup {
			kept = append(kept, e)
		}
	}
	for _, name := range sortedKeys(extra) {
		kept = append(kept, mcp.Entry{Name: name, Scope: mcp.ScopeDynamic, Config: extra[name]})
	}
	return kept
}
