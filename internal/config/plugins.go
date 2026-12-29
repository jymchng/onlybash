package config

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/pin"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/skills"
)

// Plugins (PRD-069). internal/plugins knows which plugins a person approved;
// this file joins that with enabledPlugins. A plugin runs when it is
// installed and approved, and the settings that apply switch it on:
//
//	managed   true or false decides
//	project   settings.local.json, then settings.json: false switches it off;
//	          true switches it on only where a person allowed it for this
//	          project, because a repository can ship either file
//	user      ~/.onlybash/settings.json: true, for a plugin installed for the
//	          user
//
// So a repository can suggest a plugin or switch one off, and never causes
// an install, an enable or a run. The hooks of a plugin the person has on may
// be guards, so no file in a repository stops them (pluginSettings.hooksOn).

// PluginStates is enabledPlugins. A value that is not true or false (Claude
// Code has other forms) is skipped, so it never stops a file from loading.
type PluginStates map[string]bool

// UnmarshalJSON implements json.Unmarshaler.
func (p *PluginStates) UnmarshalJSON(b []byte) error {
	var raw map[string]any
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	for k, v := range raw {
		if on, ok := v.(bool); ok {
			if *p == nil {
				*p = PluginStates{}
			}
			(*p)[k] = on
		}
	}
	return nil
}

// KnownMarketplaces is extraKnownMarketplaces: name → its source, as a source
// `onlybash plugin marketplace add` takes.
type KnownMarketplaces map[string]string

// UnmarshalJSON implements json.Unmarshaler.
func (k *KnownMarketplaces) UnmarshalJSON(b []byte) error {
	var raw map[string]struct {
		Source struct {
			Source, Repo, URL, Path, Ref string
		} `json:"source"`
	}
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	for name, m := range raw {
		src := m.Source.Repo + m.Source.URL + m.Source.Path
		if m.Source.Ref != "" {
			src += "#" + m.Source.Ref
		}
		if src != "" && plugins.ValidName(name) {
			if *k == nil {
				*k = KnownMarketplaces{}
			}
			(*k)[name] = src
		}
	}
	return nil
}

// PluginStore is ~/.onlybash/plugins.
func PluginStore() plugins.Store {
	return plugins.Store{Root: filepath.Join(Home(), "plugins"), Policy: func() (*plugins.SourcePolicy, error) {
		s, err := readKnown(ManagedSettingsPath())
		if err != nil {
			return nil, err
		}
		p := &plugins.SourcePolicy{Listed: s.StrictKnownMarketplaces != nil, Blocked: s.BlockedMarketplaces, From: ManagedSettingsPath()}
		if p.Listed {
			p.Allowed = *s.StrictKnownMarketplaces
		}
		return p, nil
	}}
}

// Scopes a plugin can be installed and switched on in.
const (
	PluginScopeUser    = "user"
	PluginScopeProject = "project" // the committed settings.json
	PluginScopeLocal   = "local"   // settings.local.json
)

// projectKey is the folder an approval is stored under: symlinks resolved,
// and a linked git worktree counted as its main checkout, so a subagent's
// worktree has its project's plugins.
func projectKey(dir string) string {
	if dir == "" {
		return ""
	}
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	for root := dir; ; root = filepath.Dir(root) {
		data, err := disk.ReadRegular(filepath.Join(root, ".git"), maxGitPointer)
		if err == nil {
			if main := mainCheckout(root, string(data)); main != "" {
				if rel, err := filepath.Rel(root, dir); err == nil {
					return filepath.Join(main, rel)
				}
			}
			return dir
		}
		if _, err := os.Lstat(filepath.Join(root, ".git")); err == nil || filepath.Dir(root) == root {
			return dir
		}
	}
}

// mainCheckout resolves a worktree's .git file. The repository must name the
// worktree back, so a downloaded folder cannot pass as an approved project.
func mainCheckout(worktree, gitFile string) string {
	if common := commonFolder(worktree, gitFile); filepath.Base(common) == ".git" {
		if main, err := filepath.EvalSymlinks(filepath.Dir(common)); err == nil {
			return main
		}
	}
	return ""
}

// maxGitPointer bounds a file of git's that holds one path.
const maxGitPointer = 1 << 16

// commonFolder is the git folder of the repository that the worktree with
// this .git file belongs to, or "".
func commonFolder(worktree, gitFile string) string {
	if pin.OfPullRequest(worktree) {
		return ""
	}
	dir, ok := strings.CutPrefix(strings.TrimSpace(gitFile), "gitdir: ")
	if !ok {
		return ""
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(worktree, dir)
	}
	parent := filepath.Dir(dir) // <main>/.git/worktrees
	if filepath.Base(parent) != "worktrees" {
		return ""
	}
	back, err := disk.ReadRegular(filepath.Join(dir, "gitdir"), maxGitPointer)
	if err != nil {
		return ""
	}
	at := strings.TrimSpace(string(back))
	if !filepath.IsAbs(at) {
		at = filepath.Join(dir, at)
	}
	if !samePath(filepath.Dir(at), worktree) {
		return ""
	}
	return filepath.Dir(parent)
}

// ProjectKey names the project of dir: a git worktree is its main checkout.
func ProjectKey(dir string) string { return projectKey(dir) }

// pluginSettings are the enabledPlugins values that apply to a project.
type pluginSettings struct {
	key           string // projectKey
	user, managed PluginStates
	// project holds one merged map per checkout (the worktree and its main
	// checkout), local settings over the committed ones.
	project []PluginStates
	// local are the settings.local.json files alone. They are meant to be the
	// person's, but nothing in one says whether it came with the repository.
	local   []PluginStates
	markets KnownMarketplaces
}

// readPluginSettings reads the settings that apply to a project. When only a
// project's file cannot be read, the user's and the managed values come with
// the error.
func readPluginSettings(projectDir string) (*pluginSettings, error) {
	out := &pluginSettings{key: projectKey(projectDir)}
	user, err := readSettings(SettingsPath())
	if err != nil {
		return nil, err
	}
	managed, err := readSettings(ManagedSettingsPath())
	if err != nil {
		return nil, err
	}
	out.user, out.managed = user.EnabledPlugins, managed.EnabledPlugins
	if projectDir == "" {
		return out, nil
	}
	dirs := []string{projectDir}
	if !samePath(projectDir, out.key) {
		dirs = append(dirs, out.key)
	}
	merged := &Settings{}
	for _, d := range dirs {
		one := &Settings{}
		shared, local := projectSettingsPaths(d)
		for _, p := range []string{shared, local} {
			if samePath(p, SettingsPath()) {
				continue // the project is the home folder
			}
			s, err := readKnown(p)
			if err != nil {
				return &pluginSettings{key: out.key, user: out.user, managed: out.managed}, err
			}
			if p == local {
				out.local = append(out.local, s.EnabledPlugins)
			}
			one.merge(&Settings{EnabledPlugins: s.EnabledPlugins})
			merged.merge(&Settings{ExtraKnownMarketplaces: s.ExtraKnownMarketplaces})
		}
		out.project = append(out.project, one.EnabledPlugins)
	}
	out.markets = merged.ExtraKnownMarketplaces
	return out, nil
}

// enabled decides one installed plugin, and says why.
func (p *pluginSettings) enabled(id string, r plugins.Record) (on bool, why string) {
	if v, ok := p.managed[id]; ok {
		return v, "managed settings"
	}
	asked, off := p.projectSays(id)
	if off {
		return false, "switched off by this project"
	}
	if asked && r.ApprovedIn(p.key) {
		return true, "this project"
	}
	if r.User && p.user[id] {
		return true, "user"
	}
	if asked {
		return false, "this project asks for it; allow it with: onlybash plugin enable " + id + " --scope project"
	}
	return false, "disabled"
}

func (p *pluginSettings) projectSays(id string) (asked, off bool) {
	for _, m := range p.project {
		v, ok := m[id]
		asked, off = asked || ok, off || ok && !v
	}
	return asked, off
}

// hooksOn decides whether a plugin's hooks run. They follow the plugin, but a
// plugin the person has on for themselves keeps them where a project's files
// say false: only their own recorded answer for this project (disable --scope
// local), with that file still saying so, stops them. user and project say
// which settings count (--setting-sources).
func (p *pluginSettings) hooksOn(id string, r plugins.Record, user, project bool) bool {
	if v, ok := p.managed[id]; ok {
		return v
	}
	mine := false
	for _, m := range p.local {
		v, ok := m[id]
		mine = mine || ok && !v && r.HooksOffIn(p.key)
	}
	if user && r.User && p.user[id] && !mine {
		return true
	}
	asked, off := p.projectSays(id)
	return project && asked && !off && r.ApprovedIn(p.key)
}

// Plugins loads the plugins that are on for a project ("" = none). Without
// installed plugins it reads one missing file and returns nothing.
//
// The problems of one plugin are of type PluginProblem.
func Plugins(projectDir string) (list []*plugins.Plugin, problems []error) {
	store := PluginStore()
	st, err := store.State()
	if err != nil {
		return nil, []error{errs.Errorf("plugins are off: %w", err)}
	}
	if len(st.Plugins) == 0 {
		return nil, nil
	}
	set, err := readPluginSettings(projectDir)
	if err != nil {
		return nil, []error{errs.Errorf("plugins are off: %w", err)}
	}
	ids := make([]string, 0, len(st.Plugins))
	for id := range st.Plugins {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	names := map[string]string{}
	for _, id := range ids {
		if on, _ := set.enabled(id, st.Plugins[id]); !on {
			continue
		}
		p, err := store.Load(id, st.Plugins[id], projectDir, pluginValues)
		if err != nil {
			problems = append(problems, PluginProblem{Plugin: id, error: err})
			continue
		}
		if other := names[p.Name]; other != "" {
			problems = append(problems, PluginProblem{Plugin: id, error: errs.Errorf("plugin %s is not loaded: %s has the same name; disable one", id, other)})
			continue
		}
		names[p.Name] = id
		for _, s := range p.Problems {
			problems = append(problems, PluginProblem{Plugin: id, error: errs.Errorf("plugin %s: %s", id, s)})
		}
		if err := p.EnsureData(); err != nil {
			problems = append(problems, PluginProblem{Plugin: id, error: errs.Errorf("plugin %s: %w", id, err)})
		}
		list = append(list, p)
	}
	for _, p := range list {
		for _, why := range unmetNeeds(p, list) {
			problems = append(problems, PluginProblem{Plugin: p.ID, error: errs.Errorf("plugin %s: %s", p.ID, why)})
		}
	}
	return list, problems
}

// unmetNeeds says which plugins that p needs are not among those that are on.
func unmetNeeds(p *plugins.Plugin, on []*plugins.Plugin) (out []string) {
	_, market, _ := plugins.SplitID(p.ID)
	for _, d := range p.Needs {
		id := d.ID(market)
		i := slices.IndexFunc(on, func(x *plugins.Plugin) bool {
			return x.ID == id || market == plugins.DirectMarketplace && x.Name == d.Name
		})
		if i < 0 || !d.Fits(on[i].Version) {
			out = append(out, "it needs "+plugins.Clean(strings.TrimSpace(id+" "+d.Version))+", which is not on")
		}
	}
	return out
}

// DirPlugins loads folders given with --plugin-dir for one conversation. One
// that --plugin-url fetched is used only as it was approved.
func DirPlugins(ctx context.Context, dirs []string, projectDir string) (list []*plugins.Plugin, problems []error) {
	for i, d := range dirs {
		inline := fmt.Sprintf("inline[%d]", i) // it has no name yet
		given := "--plugin-dir " + d
		t, from, fetched, err := PluginStore().URLTree(ctx, d)
		if fetched {
			given = strings.TrimSpace("--plugin-url " + from)
		} else {
			t, err = plugins.ScanDir(ctx, d)
		}
		if err != nil {
			problems = append(problems, PluginProblem{Plugin: inline, Path: d, error: errs.Errorf("%s: %w", given, err)})
			continue
		}
		id := plugins.ID(filepath.Base(d), plugins.InlineMarketplace)
		p, err := plugins.LoadDir(t, plugins.DataDir(PluginStore().Root, id), projectDir, pluginValues)
		if err != nil {
			problems = append(problems, PluginProblem{Plugin: inline, Path: d, error: errs.Errorf("%s: %w", given, err)})
			continue
		}
		for _, s := range p.Problems {
			problems = append(problems, PluginProblem{Plugin: id, Path: d, error: errs.Errorf("%s: %s", given, s)})
		}
		if err := p.EnsureData(); err != nil {
			problems = append(problems, PluginProblem{Plugin: id, Path: d, error: err})
		}
		if len(p.Monitors)+len(p.Programs) > 0 { // nothing pins what would run
			p.Monitors, p.Programs = nil, nil
			problems = append(problems, PluginProblem{Plugin: id, Path: d, error: errs.Errorf("%s: its monitors and the programs in bin/ are not used; install the plugin to approve them", given)})
		}
		list = append(list, p)
	}
	return list, problems
}

// PluginProblem says why a plugin, or a part of it, did not load.
type PluginProblem struct {
	Plugin string // its id, or inline[N] for a --plugin-dir folder that is none
	Path   string // of a --plugin-dir folder
	error
}

// Unwrap is for errors.Is.
func (p PluginProblem) Unwrap() error { return p.error }

// PluginSkills are the plugins' skills and commands.
func PluginSkills(list []*plugins.Plugin) []skills.Skill {
	var out []skills.Skill
	for _, p := range list {
		out = append(append(out, p.Skills...), p.Commands...)
	}
	return out
}

// PluginServers are the plugins' MCP servers.
func PluginServers(list []*plugins.Plugin) []mcp.Entry {
	var out []mcp.Entry
	for _, p := range list {
		for _, s := range p.Servers {
			out = append(out, mcp.Entry{Name: s.FullName(p.Name), Scope: mcp.ScopePlugin, Config: s.Config, Source: p.ID, Root: p.Root, Secrets: p.Secrets()})
		}
	}
	return out
}

func pluginServers(projectDir string) []mcp.Entry {
	list, _ := Plugins(projectDir)
	return PluginServers(list)
}

// PluginHooks are the hooks of one installed plugin (PRD-058 runs them).
type PluginHooks struct {
	ID   string
	Root string
	Hash string // of the whole plugin, as approved
	// Version is the plugins.HookVersion of its approval; 0 before 4.
	Version int
	// Sources are its hooks. The person saw them when they approved the
	// plugin, so they take no second approval.
	Sources []plugins.HookSource
	// Monitors were approved in the same way. They are no guards, so they
	// follow Enabled, which a project's file can switch off.
	Monitors []plugins.Monitor
	// Err says why they cannot run; Sources is then empty.
	Err error
	// Verify checks the installed copy again, for use just before a run.
	Verify func() error
}

// PluginHookSources returns the hooks that run in a project ("" = none), by
// plugin id. user and project say which settings count.
func PluginHookSources(projectDir string, user, project bool) ([]PluginHooks, error) {
	store := PluginStore()
	st, err := store.State()
	if err != nil {
		return nil, err
	}
	if len(st.Plugins) == 0 {
		return nil, nil
	}
	set, setErr := readPluginSettings(projectDir)
	if set == nil {
		return nil, setErr
	}
	var out []PluginHooks
	for _, id := range slices.Sorted(maps.Keys(st.Plugins)) {
		r := st.Plugins[id]
		h := PluginHooks{ID: id, Root: filepath.Join(store.Root, filepath.FromSlash(r.Dir)), Hash: r.Hash, Version: r.HookVersion, Verify: func() error { return store.Verify(r) }}
		if !set.hooksOn(id, r, user, project) {
			// A project file that cannot be read may ask for this one.
			if setErr == nil || !project || !r.ApprovedIn(set.key) {
				continue
			}
			h.Err = setErr
			out = append(out, h)
			continue
		}
		p, err := store.Load(id, r, projectDir, pluginValues)
		if err != nil {
			h.Err = err
			out = append(out, h)
			continue
		}
		if on, _ := set.enabled(id, r); on {
			h.Monitors = p.Monitors
		}
		if len(p.Hooks)+len(h.Monitors) == 0 {
			continue
		}
		_ = p.EnsureData() // a hook that needs the folder says so itself
		h.Sources = p.Hooks
		out = append(out, h)
	}
	return out, nil
}

// PluginStatus is one row of `onlybash plugin list` and /plugin.
type PluginStatus struct {
	ID          string `json:"id"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	Installed   bool   `json:"installed"`
	Enabled     bool   `json:"enabled"`
	// Reason says what decided Enabled.
	Reason  string   `json:"reason,omitempty"`
	Source  string   `json:"source,omitempty"`
	Commit  string   `json:"commit,omitempty"`
	Hash    string   `json:"hash,omitempty"`
	Path    string   `json:"path,omitempty"`
	Skills  []string `json:"skills,omitempty"`
	Servers []string `json:"mcp_servers,omitempty"`
	Agents  []string `json:"agents,omitempty"`
	// Languages are its language servers.
	Languages []string `json:"language_servers,omitempty"`
	// Hooks counts its hook files; HooksOn is whether they run, which they
	// can where Enabled is false.
	Styles []string `json:"output_styles,omitempty"`
	Themes []string `json:"themes,omitempty"`
	// Workflows are its workflow scripts, by file.
	Workflows []string `json:"workflows,omitempty"`
	Monitors  []string `json:"monitors,omitempty"`
	// Programs are those in its bin/.
	Programs []string `json:"programs,omitempty"`
	// Options are what the plugin asks for, a sensitive value not shown.
	Options  []PluginOption `json:"options,omitempty"`
	Hooks    int            `json:"hooks,omitempty"`
	HooksOn  bool           `json:"hooks_on,omitempty"`
	Problems []string       `json:"problems,omitempty"`
}

// PluginStamp changes when a file changes that says which plugins there are and
// which are on in a project. It costs a look at each, not the reading.
func PluginStamp(projectDir string) string {
	root := PluginStore().Root
	files := []string{filepath.Join(root, "installed.json"), filepath.Join(root, "options.json"), SettingsPath(), ManagedSettingsPath()}
	if projectDir != "" {
		for _, d := range []string{projectDir, projectKey(projectDir)} {
			shared, local := projectSettingsPaths(d)
			files = append(files, shared, local)
		}
	}
	stamp := ""
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			stamp += fmt.Sprint(st.Size(), st.ModTime().UnixNano())
		}
		stamp += ";"
	}
	return stamp
}

// PluginList reports every installed plugin and those the project's
// settings suggest, and marketplaces the project suggests that are not
// registered (name → source).
func PluginList(projectDir string) (list []PluginStatus, suggested map[string]string, err error) {
	store := PluginStore()
	st, err := store.State()
	if err != nil {
		return nil, nil, err
	}
	set, err := readPluginSettings(projectDir)
	if err != nil {
		return nil, nil, err
	}
	var on []*plugins.Plugin
	for id, r := range st.Plugins {
		s := PluginStatus{ID: id, Version: plugins.Clean(r.Version), Installed: true, Source: r.Source.String(), Commit: r.Commit, Hash: r.Hash,
			Path: filepath.Join(store.Root, filepath.FromSlash(r.Dir))}
		s.Enabled, s.Reason = set.enabled(id, r)
		p, err := store.Load(id, r, projectDir, pluginValues)
		if err != nil {
			s.Enabled, s.Reason, s.Problems = false, "withheld", []string{err.Error()}
		} else {
			if s.Enabled {
				on = append(on, p)
			}
			s.Description, s.Problems = plugins.Clean(p.Description), p.Problems
			for _, k := range PluginSkills([]*plugins.Plugin{p}) {
				s.Skills = append(s.Skills, k.Name)
			}
			for _, v := range p.Servers {
				s.Servers = append(s.Servers, v.FullName(p.Name))
			}
			for _, v := range p.Languages {
				s.Languages = append(s.Languages, plugins.Clean(v.Name))
			}
			for _, a := range p.Agents {
				s.Agents = append(s.Agents, plugins.Clean(p.Name+":"+strings.TrimSuffix(path.Base(a.Path), ".md")))
			}
			for _, f := range p.Styles {
				s.Styles = append(s.Styles, plugins.Clean(p.Name+":"+strings.TrimSuffix(path.Base(f), ".md")))
			}
			for _, f := range p.Themes {
				s.Themes = append(s.Themes, plugins.Clean(p.Name+":"+strings.TrimSuffix(path.Base(f), ".json")))
			}
			for _, f := range p.Workflows {
				s.Workflows = append(s.Workflows, plugins.Clean(f))
			}
			for _, m := range p.Monitors {
				s.Monitors = append(s.Monitors, plugins.Clean(m.Name))
			}
			for _, f := range p.Programs {
				s.Programs = append(s.Programs, plugins.Clean(f))
			}
			for _, o := range p.Options {
				s.Options = append(s.Options, PluginOption{Name: o.Key, Value: o.Shown(), Set: o.Saved, Missing: o.Missing()})
			}
			s.Hooks = len(p.Hooks)
			if s.HooksOn = s.Hooks > 0 && set.hooksOn(id, r, true, true); s.HooksOn && !s.Enabled {
				s.Reason += "; its hooks still run, stop them with: onlybash plugin disable " + id + " --scope local"
			}
		}
		list = append(list, s)
	}
	for _, p := range on {
		i := slices.IndexFunc(list, func(s PluginStatus) bool { return s.ID == p.ID })
		list[i].Problems = append(list[i].Problems, unmetNeeds(p, on)...)
	}
	seen := map[string]bool{}
	for _, m := range set.project {
		for id, on := range m {
			if _, _, bad := plugins.SplitID(id); bad != nil || !on || seen[id] {
				continue
			}
			seen[id] = true
			if _, ok := st.Plugins[id]; !ok {
				list = append(list, PluginStatus{ID: id, Reason: "suggested by this project; install it with: onlybash plugin install " + id + " --scope project"})
			}
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	for name, src := range set.markets {
		if _, ok := st.Marketplaces[name]; !ok {
			if suggested == nil {
				suggested = map[string]string{}
			}
			suggested[name] = plugins.Clean(src)
		}
	}
	return list, suggested, nil
}

// pluginScopeFile is the settings file a scope writes, and the project its
// approval is stored under.
func pluginScopeFile(scope, projectDir string) (path, project string, err error) {
	shared, local := projectSettingsPaths(projectDir)
	switch scope {
	case PluginScopeUser:
		return SettingsPath(), "", nil
	case PluginScopeProject, PluginScopeLocal:
		path = shared
		if scope == PluginScopeLocal {
			path = local
		}
		if projectDir == "" || samePath(path, SettingsPath()) {
			return "", "", errs.Errorf("there is no project here for --scope %s", scope)
		}
		return path, projectKey(projectDir), nil
	}
	return "", "", errs.Errorf("unknown scope %q (want user, project or local)", scope)
}

//go:noinline
func setPluginState(path, id string, on *bool) error {
	return editSettingsAt(path, "enabledPlugins", func(raw map[string]any) {
		m, _ := raw["enabledPlugins"].(map[string]any)
		if m == nil {
			m = map[string]any{}
		}
		if on == nil {
			delete(m, id)
		} else {
			m[id] = *on
		}
		if raw["enabledPlugins"] = m; len(m) == 0 {
			delete(raw, "enabledPlugins")
		}
	})
}

// InstallPlugin installs what a person just reviewed and approved, and
// switches it on in a scope (unless the plugin asks to start switched off).
func InstallPlugin(ctx context.Context, g *plugins.Staged, scope, projectDir string) error {
	return installPlugin(ctx, g, scope, projectDir, !g.DefaultOff)
}

func installPlugin(ctx context.Context, g *plugins.Staged, scope, projectDir string, on bool) error {
	path, project, err := pluginScopeFile(scope, projectDir)
	if err != nil {
		g.Discard()
		return err
	}
	if err := g.Commit(ctx, project); err != nil {
		return err
	}
	return setPluginState(path, g.ID, &on)
}

// UpdatePlugin replaces an installed plugin with a reviewed version, keeping
// where it is on.
func UpdatePlugin(ctx context.Context, g *plugins.Staged) error {
	st, err := PluginStore().State()
	if err != nil {
		g.Discard()
		return err
	}
	r := st.Plugins[g.ID]
	if !r.User && len(r.Projects) > 0 {
		return g.Commit(ctx, r.Projects[0])
	}
	return g.Commit(ctx, "")
}

// PluginScope finds the scope that mentions a plugin, nearest first, as
// Claude Code does when --scope is left out.
func PluginScope(projectDir, id string) string {
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		for _, f := range []struct{ path, scope string }{{local, PluginScopeLocal}, {shared, PluginScopeProject}} {
			if s, err := readKnown(f.path); err == nil && !samePath(f.path, SettingsPath()) {
				if _, ok := s.EnabledPlugins[id]; ok {
					return f.scope
				}
			}
		}
	}
	return PluginScopeUser
}

// SetPluginEnabled switches an installed plugin on or off in a scope.
// Switching it on is a person's decision and is recorded as their approval
// for that scope.
func SetPluginEnabled(ctx context.Context, projectDir, scope, id string, on bool) error {
	path, project, err := pluginScopeFile(scope, projectDir)
	if err != nil {
		return err
	}
	st, err := PluginStore().State()
	if err != nil {
		return err
	}
	if _, ok := st.Plugins[id]; !ok {
		return errs.Errorf("%s is not installed", plugins.Clean(id))
	}
	if on {
		if err := PluginStore().Allow(ctx, id, project); err != nil {
			return err
		}
	} else if scope == PluginScopeLocal {
		if err := PluginStore().HooksOff(ctx, id, project); err != nil {
			return err
		}
	}
	return setPluginState(path, id, &on)
}

// UninstallPlugin removes a plugin from a scope; the copies go with the last
// one.
func UninstallPlugin(ctx context.Context, projectDir, scope, id string, keepData bool) (gone bool, err error) {
	path, project, err := pluginScopeFile(scope, projectDir)
	if err != nil {
		return false, err
	}
	gone, err = PluginStore().Remove(ctx, id, project, keepData)
	if err != nil {
		return false, err
	}
	if gone && !keepData {
		if err := forgetPluginOptions(ctx, id); err != nil {
			return gone, err
		}
	}
	return gone, setPluginState(path, id, nil)
}

// ResolvePluginID completes a bare plugin name to the installed id.
func ResolvePluginID(name string) (string, error) {
	if strings.Contains(name, "@") {
		_, _, err := plugins.SplitID(name)
		return name, err
	}
	st, err := PluginStore().State()
	if err != nil {
		return "", err
	}
	var hits []string
	for id := range st.Plugins {
		if n, _, _ := strings.Cut(id, "@"); n == name {
			hits = append(hits, id)
		}
	}
	sort.Strings(hits)
	switch len(hits) {
	case 0:
		return "", errs.Errorf("no installed plugin %q", plugins.Clean(name))
	case 1:
		return hits[0], nil
	}
	return "", errs.Errorf("%q could be any of: %s", name, strings.Join(hits, ", "))
}

// PluginThemes are the theme files of the plugins that are on, by
// "plugin:name".
func PluginThemes(projectDir string) map[string]string {
	on, _ := Plugins(projectDir)
	out := map[string]string{}
	for _, p := range on {
		for _, f := range p.Themes {
			out[p.Name+":"+strings.TrimSuffix(path.Base(f), ".json")] = filepath.Join(p.Root, filepath.FromSlash(f))
		}
	}
	return out
}
