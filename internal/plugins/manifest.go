package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/lsp"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

// Manifest files, in the order they are tried: Claude Code's, Codex's own
// and the portable one Codex also reads.
const (
	claudeManifest   = ".claude-plugin/plugin.json"
	codexManifest    = ".codex-plugin/plugin.json"
	portableManifest = "plugin.json"
)

// Plugin is what a plugin's files contribute.
type Plugin struct {
	ID          string
	Name        string // the namespace of its components
	Version     string
	Description string
	Root        string
	// Data is ${CLAUDE_PLUGIN_DATA}, kept across updates.
	Data string

	Skills   []skills.Skill
	Commands []skills.Skill
	Servers  []Server
	Agents   []AgentFile
	Hooks    []HookSource
	// Languages are its language servers, ready to start.
	Languages []*lsp.Server
	// Styles and Themes are its output style and theme files, with slashes.
	Styles []string
	Themes []string
	// Workflows are its workflow scripts (PRD-081), with slashes.
	Workflows []string
	// Monitors run beside a conversation, and Programs are the names in bin/,
	// which the agent's commands find (programs.go).
	Monitors []Monitor
	Programs []string
	// Options are the values it asks for (options.go).
	Options []Option
	// Needs are the plugins it depends on.
	Needs []Dependency

	// Unsupported names parts OnlyBash does not use; Problems are parts it
	// could not read.
	Unsupported []string
	Problems    []string

	defaultOff bool
	helpers    bool     // a server has a cwd or headersHelper
	languages  []string // the language servers as declared, for review
	secrets    []string // the sensitive values in Servers and Hooks
}

// Server is one MCP server.
type Server struct {
	Name string // as written in the plugin
	// Declared is the entry as written, for review; Config is ready to start.
	Declared mcp.ServerConfig
	Config   mcp.ServerConfig
	// For review: the bundle it is from, and the secrets in its command line.
	bundle  string
	exposed []string
}

// FullName is the server's name in OnlyBash, as in Claude Code: its tools are
// mcp__plugin_<plugin>_<server>__<tool>.
func (s Server) FullName(plugin string) string { return "plugin:" + plugin + ":" + s.Name }

// AgentFile is one agents/*.md file.
type AgentFile struct {
	Plugin string // namespace: the agent is "<Plugin>:<name>"
	Path   string // relative to the plugin, with slashes
	// Vars are pairs of a variable and its value, as strings.NewReplacer.
	Vars []string
}

// HookSource is one hooks object: event name → matchers, as in settings.
type HookSource struct {
	PluginID string
	Plugin   string
	// File is where it is written, relative to the plugin.
	File string
	// Hooks is the event map as written, with ${CLAUDE_PLUGIN_ROOT} and the
	// like not yet replaced; Env holds their values.
	Hooks json.RawMessage
	Env   map[string]string
	// Options are the values of ${user_config.KEY}, by KEY.
	Options map[string]string
}

type manifest struct {
	Name           string          `json:"name"`
	Version        string          `json:"version"`
	Description    string          `json:"description"`
	DefaultEnabled *bool           `json:"defaultEnabled"`
	Strict         *bool           `json:"strict"` // marketplace entries only
	Skills         json.RawMessage `json:"skills"`
	Commands       json.RawMessage `json:"commands"`
	Agents         json.RawMessage `json:"agents"`
	Hooks          json.RawMessage `json:"hooks"`
	MCPServers     json.RawMessage `json:"mcpServers"`
	LSPServers     json.RawMessage `json:"lspServers"`
	OutputStyles   json.RawMessage `json:"outputStyles"`
	Themes         json.RawMessage `json:"themes"`
	Workflows      json.RawMessage `json:"workflows"`
	Monitors       json.RawMessage `json:"monitors"`
	Experimental   struct {
		Themes   json.RawMessage `json:"themes"`
		Monitors json.RawMessage `json:"monitors"`
	} `json:"experimental"`
	UserConfig   json.RawMessage   `json:"userConfig"`
	Dependencies []json.RawMessage `json:"dependencies"`
	Extensions   map[string]struct {
		Hooks json.RawMessage `json:"hooks"`
	} `json:"extensions"`
}

//go:noinline
func set(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }

// Options for Load.
type loadOptions struct {
	id         string
	data       string
	projectDir string
	// entry is the marketplace entry, which can add to plugin.json or stand
	// in for it.
	entry json.RawMessage
	// unseen: see Record.Helpers.
	unseen bool
	// noLanguages: see Record.Languages.
	noLanguages bool
	// noPrograms: approved before HookVersion 17.
	noPrograms bool
	// values reads the saved option values of the plugin with this id. Without
	// it the plugin is read for a review: nobody has answered yet, and a
	// server that needs an answer is listed all the same.
	values Values
	// badBundles says why bundles could not be unpacked just now (bundle.go).
	badBundles map[string]error
}

// readManifest reads plugin.json, and the marketplace entry beside it. where is
// "" without a plugin.json.
func readManifest(t *Tree, rawEntry json.RawMessage) (m, entry manifest, where string, err error) {
	for _, f := range []string{claudeManifest, codexManifest, portableManifest} {
		if !t.has(f) {
			continue
		}
		data, err := t.read(f)
		if err != nil {
			return m, entry, "", err
		}
		if f == portableManifest && !bytes.Contains(data, []byte("agent-plugins.org")) {
			continue // some other tool's plugin.json
		}
		if err := json.Unmarshal(data, &m); err != nil {
			return m, entry, "", errs.Errorf("%s: %w", f, err)
		}
		where = f
		break
	}
	if len(rawEntry) > 0 {
		if err := json.Unmarshal(rawEntry, &entry); err != nil {
			return m, entry, "", errs.Errorf("marketplace entry: %w", err)
		}
	}
	if where == "" {
		m = entry
	}
	return m, entry, where, nil
}

// load reads a plugin's components from its listed files. A part that is
// wrong is reported in Problems; only an unusable plugin is an error.
func load(t *Tree, o loadOptions) (*Plugin, error) {
	p := &Plugin{ID: o.id, Root: t.Root, Data: o.data}
	l := &loader{t: t, p: p, project: o.projectDir, unseen: o.unseen, options: map[string]string{}, hidden: map[string]bool{}}

	m, entry, where, err := readManifest(t, o.entry)
	if err != nil {
		return nil, err
	}
	extra := []json.RawMessage{} // skills, commands, agents from the entry
	if where == "" {
		where = "marketplace entry"
	} else {
		adds := set(entry.Skills) || set(entry.Commands) || set(entry.Agents) || set(entry.Hooks)
		if adds && entry.Strict != nil && !*entry.Strict {
			return nil, errors.New("conflicting manifests: both plugin.json and the marketplace entry list components")
		}
		extra = []json.RawMessage{entry.Skills, entry.Commands, entry.Agents}
		if set(entry.Hooks) || set(entry.MCPServers) || set(entry.LSPServers) {
			p.Problems = append(p.Problems, "hooks, MCP servers and language servers in the marketplace entry are ignored: the plugin has its own manifest")
		}
		if m.Version == "" {
			m.Version = entry.Version
		}
		if m.Description == "" {
			m.Description = entry.Description
		}
		if entry.DefaultEnabled != nil {
			m.DefaultEnabled = entry.DefaultEnabled
		}
	}
	if m.Name == "" {
		name, _, _ := strings.Cut(o.id, "@")
		m.Name = name
	}
	if m.Name == "" {
		m.Name = filepath.Base(t.Root)
	}
	if !ValidName(m.Name) {
		return nil, errs.Errorf("invalid plugin name %q (letters, digits, '.', '_' and '-')", Clean(m.Name))
	}
	p.Name, p.Version, p.Description = m.Name, m.Version, m.Description
	p.defaultOff = m.DefaultEnabled != nil && !*m.DefaultEnabled
	l.vars = p.vars(o.projectDir)
	p.Options = readOptions(m.UserConfig, l.problem)
	l.review = o.values == nil
	l.bundles(m.MCPServers, o.badBundles)
	var values map[string]any
	if !l.review && len(p.Options) > 0 {
		id := o.id
		if id == "" {
			id = ID(p.Name, InlineMarketplace)
		}
		var err error
		if values, err = o.values(id); err != nil {
			l.problem("options: %v", err)
		}
	}
	l.use(values)
	if where != "marketplace entry" {
		m.Dependencies = append(m.Dependencies, entry.Dependencies...)
	}
	l.needs(m.Dependencies)

	l.skills(m.Skills, false)
	l.commands(m.Commands, false)
	l.agents(m.Agents, false)
	if len(extra) == 3 {
		l.skills(extra[0], true)
		l.commands(extra[1], true)
		l.agents(extra[2], true)
	}
	if !set(m.Experimental.Themes) {
		m.Experimental.Themes = m.Themes
	}
	p.Styles = l.files("outputStyles", m.OutputStyles, "output-styles", ".md")
	p.Themes = l.files("themes", m.Experimental.Themes, "themes", ".json")
	p.Workflows = l.files("workflows", m.Workflows, "workflows", ".js")
	if where != "marketplace entry" {
		p.Styles = append(p.Styles, l.files("outputStyles", entry.OutputStyles, "", ".md")...)
		p.Themes = append(p.Themes, l.files("themes", entry.Themes, "", ".json")...)
		p.Workflows = append(p.Workflows, l.files("workflows", entry.Workflows, "", ".js")...)
	}
	if t.has("hooks/hooks.json") {
		l.hooks(where, json.RawMessage(`"./hooks/hooks.json"`))
	}
	l.hooks(where, m.Hooks)
	l.hooks(where, m.Extensions["com.openai"].Hooks)
	servers := map[string]Server{}
	for _, f := range []string{mcp.ProjectFile, "mcp.json"} {
		if t.has(f) {
			l.servers(servers, json.RawMessage(`"./`+f+`"`))
		}
	}
	l.servers(servers, m.MCPServers)
	for _, n := range sortedKeys(servers) {
		p.Servers = append(p.Servers, servers[n])
	}

	if t.has(".lsp.json") {
		l.languages(json.RawMessage(`"./.lsp.json"`))
	}
	l.languages(m.LSPServers)
	if o.noLanguages && len(p.Languages) > 0 {
		p.Languages, p.languages = nil, nil
		l.problem("its language servers do not run: you approved it before OnlyBash had them; look at it with: onlybash plugin update %s", p.ID)
	}

	if !set(m.Experimental.Monitors) {
		m.Experimental.Monitors = m.Monitors
	}
	l.programs(m.Experimental.Monitors, o.noPrograms)

	if t.has(".app.json") {
		p.Unsupported = append(p.Unsupported, "apps")
	}
	for i := range p.Problems {
		p.Problems[i] = Clean(p.Problems[i])
	}
	for i := range p.Unsupported {
		p.Unsupported[i] = Clean(p.Unsupported[i])
	}
	return p, nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// empty reports a folder with nothing a plugin could contribute.
func (p *Plugin) empty() bool {
	return len(p.Skills)+len(p.Commands)+len(p.Servers)+len(p.Agents)+len(p.Hooks)+len(p.Styles)+len(p.Themes)+len(p.Workflows)+len(p.Languages)+len(p.Monitors)+len(p.Programs)+len(p.Options)+len(p.Needs)+len(p.Problems)+len(p.Unsupported) == 0
}

// vars are the path variables a plugin may use.
func (p *Plugin) vars(projectDir string) map[string]string {
	v := map[string]string{"CLAUDE_PLUGIN_ROOT": p.Root, "CLAUDE_PLUGIN_DATA": p.Data}
	if projectDir != "" {
		v["CLAUDE_PROJECT_DIR"] = projectDir
	}
	return v
}

type loader struct {
	t       *Tree
	p       *Plugin
	project string
	vars    map[string]string
	options map[string]string
	hidden  map[string]bool // options with a sensitive value
	unseen  bool
	review  bool // see loadOptions.values
	bundled []*bundle
	started map[string]Server // where startBundle adds
}

//go:noinline
func (l *loader) problem(format string, a ...any) {
	l.p.Problems = append(l.p.Problems, fmt.Sprintf(format, a...))
}

// files are the files with an ending that a manifest value names, else those
// of the plugin's own folder.
func (l *loader) files(key string, raw json.RawMessage, folder, ending string) (out []string) {
	list := []string{folder}
	if set(raw) {
		list = l.paths(key, raw)
	} else if folder == "" {
		return nil
	}
	for _, a := range list {
		if l.t.has(a) && !strings.HasSuffix(a, ending) {
			l.problem("%s: %s is not used: its name does not end in %s", key, a, ending)
		}
		for _, f := range l.t.paths() {
			if (f == a || a == "." || within(f, a)) && strings.HasSuffix(f, ending) {
				out = append(out, f)
			}
		}
	}
	return out
}

// varPairs are the variables for a text the model reads: a sensitive value
// does not go there.
func (l *loader) varPairs() []string {
	out := l.allPairs()
	for i := 0; i < len(out); i += 2 {
		if k := strings.TrimSuffix(strings.TrimPrefix(out[i], "${user_config."), "}"); k != out[i] && l.hidden[k] {
			out[i+1] = "[the option " + k + ", which is not shown]"
		}
	}
	return out
}

func (l *loader) allPairs() []string {
	var out []string
	for _, k := range sortedKeys(l.vars) {
		out = append(out, "${"+k+"}", l.vars[k])
	}
	for _, k := range sortedKeys(l.options) {
		out = append(out, "${user_config."+k+"}", l.options[k])
	}
	return out
}

// paths reads a manifest value that is one path or a list of them.
func (l *loader) paths(key string, raw json.RawMessage) []string {
	var list []string
	var one string
	if json.Unmarshal(raw, &one) == nil {
		list = []string{one}
	} else if json.Unmarshal(raw, &list) != nil {
		l.problem("%s: want a path or a list of paths", key)
		return nil
	}
	var out []string
	for _, s := range list {
		if c, ok := l.path(key, s); ok {
			out = append(out, c)
		}
	}
	return out
}

// path checks one component path: "./…" inside the plugin.
func (l *loader) path(key, s string) (string, bool) {
	c := path.Clean(s)
	if s != "." && !strings.HasPrefix(s, "./") || c != "." && !safePath(c) || strings.Contains(s, "..") {
		l.problem("%s: %q must start with ./ and stay inside the plugin", key, s)
		return "", false
	}
	if c != "." && !l.t.has(c) && !l.t.hasDir(c) {
		l.problem("%s: %s not found", key, c)
		return "", false
	}
	return c, true
}

func (l *loader) skill(dir, name string) {
	file := path.Join(dir, skills.FileName)
	if !ValidName(name) {
		l.problem("skill %q: invalid name", name)
		return
	}
	data, err := l.t.read(file)
	if err != nil {
		l.problem("%v", err)
		return
	}
	full := l.p.Name + ":" + name
	if _, dup := skills.Find(l.p.Skills, full); dup {
		return
	}
	l.p.Skills = append(l.p.Skills, l.fromPlugin(skills.PluginSkill{Name: name, Doc: string(data), File: l.abs(file)}))
}

func (l *loader) fromPlugin(s skills.PluginSkill) skills.Skill {
	s.Plugin, s.Vars = l.p.Name, l.varPairs()
	k := skills.FromPlugin(s)
	k.Description, k.ArgumentHint = Clean(strings.Join(strings.Fields(k.Description), " ")), Clean(k.ArgumentHint)
	for _, m := range k.Misread {
		l.problem("%s: %s", s.Name, m)
	}
	return k
}

func (l *loader) abs(rel string) string { return filepath.Join(l.t.Root, filepath.FromSlash(rel)) }

// skills reads skills/ (always) and the folders the manifest adds.
func (l *loader) skills(raw json.RawMessage, onlyExtra bool) {
	dirs := []string{}
	if !onlyExtra {
		dirs = append(dirs, "skills")
	}
	if set(raw) {
		dirs = append(dirs, l.paths("skills", raw)...)
	} else if !onlyExtra && !l.t.hasDir("skills") && l.t.has(skills.FileName) {
		dirs = append(dirs, ".") // the whole plugin is one skill
	}
	for _, d := range dirs {
		if l.t.has(path.Join(d, skills.FileName)) {
			name := path.Base(d)
			if d == "." {
				name = l.p.Name
			}
			l.skill(d, name)
			continue
		}
		for _, f := range l.t.paths() {
			if path.Base(f) == skills.FileName && path.Dir(path.Dir(f)) == d {
				l.skill(path.Dir(f), path.Base(path.Dir(f)))
			}
		}
	}
}

func (l *loader) command(name string, s skills.PluginSkill) {
	if name = skills.NormalName(name); !skills.ValidCommandName(name) {
		l.problem("command %q: invalid name", name)
		return
	}
	full := l.p.Name + ":" + name
	if _, dup := skills.Find(l.p.Skills, full); dup {
		return
	}
	if _, dup := skills.Find(l.p.Commands, full); dup {
		return
	}
	s.Name, s.Command = name, true
	l.p.Commands = append(l.p.Commands, l.fromPlugin(s))
}

func (l *loader) commandFile(name, file string) {
	data, err := l.t.read(file)
	if err != nil {
		l.problem("%v", err)
		return
	}
	l.command(name, skills.PluginSkill{Doc: string(data), File: l.abs(file)})
}

// commands reads commands/, or what the manifest names instead of it.
func (l *loader) commands(raw json.RawMessage, onlyExtra bool) {
	var list []string
	switch {
	case set(raw) && bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")):
		var m map[string]struct {
			Source, Content, Description, ArgumentHint string
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			l.problem("commands: %v", err)
			return
		}
		for _, name := range sortedKeys(m) {
			c := m[name]
			before := len(l.p.Commands)
			switch {
			case (c.Source == "") == (c.Content == ""):
				l.problem("command %q: set either source or content", name)
			case c.Content != "":
				l.command(name, skills.PluginSkill{Doc: c.Content})
			default:
				if f, ok := l.path("commands", c.Source); ok {
					l.commandFile(name, f)
				}
			}
			if len(l.p.Commands) > before {
				k := &l.p.Commands[before]
				if c.Description != "" {
					k.Description = Clean(c.Description)
				}
				if c.ArgumentHint != "" {
					k.ArgumentHint = Clean(c.ArgumentHint)
				}
			}
		}
		return
	case set(raw):
		list = l.paths("commands", raw)
	case !onlyExtra && l.t.hasDir("commands"):
		list = []string{"commands"}
	}
	for _, c := range list {
		if l.t.has(c) {
			if !strings.HasSuffix(c, ".md") {
				l.notMarkdown("commands", c)
				continue
			}
			l.commandFile(strings.TrimSuffix(path.Base(c), ".md"), c)
			continue
		}
		for _, f := range l.t.paths() {
			if name, ok := skills.CommandFileName(strings.TrimPrefix(f, c+"/")); ok && within(f, c) {
				l.commandFile(name, f)
			}
		}
	}
}

// notMarkdown tells the author why a file that the manifest names is not there.
func (l *loader) notMarkdown(key, file string) {
	l.problem("%s: %s is not loaded: the name of a file listed here must end in .md, in small letters", key, file)
}

func (l *loader) agents(raw json.RawMessage, onlyExtra bool) {
	var list []string
	if set(raw) {
		list = l.paths("agents", raw)
	} else if !onlyExtra && l.t.hasDir("agents") {
		list = []string{"agents"}
	}
	for _, a := range list {
		if l.t.has(a) && !strings.HasSuffix(a, ".md") {
			l.notMarkdown("agents", a)
		}
		for _, f := range l.t.paths() {
			if (f == a || within(f, a)) && strings.HasSuffix(f, ".md") {
				l.p.Agents = append(l.p.Agents, AgentFile{Plugin: l.p.Name, Path: f, Vars: l.varPairs()})
			}
		}
	}
}

// each walks a manifest value that is a path, an object, or a list of both,
// handing over each object with the file it came from.
func (l *loader) each(key, where string, raw json.RawMessage, fn func(file string, obj json.RawMessage)) {
	if !set(raw) {
		return
	}
	switch b := bytes.TrimSpace(raw); b[0] {
	case '[':
		var list []json.RawMessage
		_ = json.Unmarshal(b, &list)
		for _, x := range list {
			if len(bytes.TrimSpace(x)) > 0 && bytes.TrimSpace(x)[0] == '[' {
				l.problem("%s: unexpected list", key)
				continue
			}
			l.each(key, where, x, fn)
		}
	case '{':
		fn(where, json.RawMessage(b))
	case '"':
		var s string
		_ = json.Unmarshal(b, &s)
		if key == "mcpServers" && isBundle(s) {
			l.startBundle(l.started, s)
			return
		}
		if !strings.HasSuffix(s, ".json") {
			l.problem("%s: %q is not supported (want a .json file)", key, s)
			return
		}
		f, ok := l.path(key, s)
		if !ok {
			return
		}
		data, err := l.t.read(f)
		if err != nil {
			l.problem("%v", err)
			return
		}
		if data = bytes.TrimSpace(data); !json.Valid(data) || data[0] != '{' {
			l.problem("%s: not a JSON object", f)
			return
		}
		fn(f, data)
	default:
		l.problem("%s: want a path or an object", key)
	}
}

//go:noinline
func (l *loader) hooks(where string, raw json.RawMessage) {
	l.each("hooks", where, raw, func(file string, obj json.RawMessage) {
		if file != where { // a hooks file wraps the event map
			var f struct {
				Hooks json.RawMessage `json:"hooks"`
			}
			if json.Unmarshal(obj, &f) != nil || !set(f.Hooks) {
				l.problem("%s: no \"hooks\" object", file)
				return
			}
			obj = f.Hooks
		}
		for _, h := range l.p.Hooks {
			if h.File == file && file != where {
				return // hooks/hooks.json named again in the manifest
			}
		}
		l.p.Hooks = append(l.p.Hooks, HookSource{PluginID: l.p.ID, Plugin: l.p.Name, File: file, Hooks: obj, Env: l.vars, Options: l.options})
	})
}

var leftoverRE = lazyregexp.New(`\$\{user_config\.([^}]*)\}`)

func (l *loader) servers(out map[string]Server, raw json.RawMessage) {
	l.started = out
	l.each("mcpServers", "manifest", raw, func(file string, obj json.RawMessage) {
		var wrapped struct {
			MCPServers json.RawMessage `json:"mcpServers"`
		}
		if json.Unmarshal(obj, &wrapped) == nil && set(wrapped.MCPServers) {
			obj = wrapped.MCPServers
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(obj, &m); err != nil {
			l.problem("%s: %v", file, err)
			return
		}
		for _, name := range sortedKeys(m) {
			if strings.HasPrefix(name, "$") {
				continue
			}
			// A later entry replaces an earlier one, even when it is unusable.
			delete(out, name)
			s, err := l.server(name, m[name])
			if err != nil {
				l.problem("MCP server %q is not started: %v", name, err)
				continue
			}
			out[name] = s
		}
	})
}

// languages reads language servers. One with the name of an earlier one takes
// its place.
func (l *loader) languages(raw json.RawMessage) {
	l.each("lspServers", "manifest", raw, func(file string, obj json.RawMessage) {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(obj, &m); err != nil {
			l.problem("%s: %v", file, err)
			return
		}
		for _, name := range sortedKeys(m) {
			s, err := lsp.Parse(name, m[name])
			if err != nil {
				l.problem("language server %q in %s is not used: %v", name, file, err)
				continue
			}
			s.Plugin = l.p.ID
			line := "language server " + Clean(name) + " for " + quoted(sortedKeys(s.Languages)...) + ": runs " + quoted(append([]string{s.Command}, s.Args...)...)
			for _, k := range sortedKeys(s.Env) {
				line += " " + quoted(k+"="+s.Env[k])
			}
			if s.Folder != "" {
				line += " in " + quoted(s.Folder)
			}
			for _, x := range []json.RawMessage{s.Options, s.Settings} { // they can name programs
				if set(x) {
					line += " with " + Clean(string(x))
				}
			}
			pairs, missing := l.allPairs(), ""
			rep := l.expand(pairs, &missing)
			s.Command, s.Folder = rep(s.Command), rep(s.Folder)
			for i := range s.Args {
				s.Args[i] = rep(s.Args[i])
			}
			env := maps.Clone(l.vars)
			for k, v := range s.Env {
				env[k] = rep(v)
			}
			s.Env = env
			for i := 1; i < len(pairs); i += 2 { // now inside JSON texts
				b, _ := json.Marshal(pairs[i])
				pairs[i] = string(b[1 : len(b)-1])
			}
			rep = l.expand(pairs, &missing)
			for _, x := range []*json.RawMessage{&s.Options, &s.Settings} {
				if set(*x) {
					*x = json.RawMessage(rep(string(*x)))
				}
			}
			s.Secrets = l.p.secrets
			if err := l.unmet(missing); err != nil {
				l.problem("language server %q is not started: %v", name, err)
				continue
			}
			at := slices.IndexFunc(l.p.Languages, func(o *lsp.Server) bool { return o.Name == name })
			if at < 0 {
				l.p.Languages, l.p.languages = append(l.p.Languages, s), append(l.p.languages, line)
			} else {
				l.p.Languages[at], l.p.languages[at] = s, line
			}
		}
	})
}

func (l *loader) server(name string, raw json.RawMessage) (Server, error) {
	if !mcp.ValidName(name) {
		return Server{}, errors.New("invalid name")
	}
	var c mcp.ServerConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		return Server{}, err
	}
	if err := c.Validate(); err != nil {
		return Server{}, err
	}
	if c.Cwd != "" || c.HeadersHelper != "" {
		if l.unseen {
			return Server{}, errs.Errorf("you approved it before OnlyBash showed its cwd and headersHelper; look at it with: onlybash plugin update %s", l.p.ID)
		}
		l.p.helpers = true
	}
	if m := leftoverRE.FindStringSubmatch(c.HeadersHelper); m != nil {
		return Server{}, errs.Errorf("its headersHelper names the option %q; a command cannot use options", m[1])
	}
	s := Server{Name: name, Declared: c}
	missing := ""
	exp := l.expand(l.allPairs(), &missing)
	c.Command, c.URL, c.Cwd = exp(c.Command), exp(c.URL), exp(c.Cwd)
	c.Args = append([]string(nil), c.Args...)
	for i := range c.Args {
		c.Args[i] = exp(c.Args[i])
	}
	env := map[string]string{}
	if c.Transport() == mcp.TypeStdio {
		for k, v := range l.vars {
			env[k] = v
		}
	}
	for k, v := range c.Env {
		env[k] = exp(v)
	}
	c.Env = env
	headers := map[string]string{}
	for k, v := range c.Headers {
		headers[k] = exp(v)
	}
	if len(headers) > 0 {
		c.Headers = headers
	}
	if err := l.unmet(missing); err != nil {
		return Server{}, err
	}
	if missing == "" {
		s.Config = c
	}
	return s, nil
}

// expand replaces variables and options; missing gets the name of an option
// without a value.
func (l *loader) expand(pairs []string, missing *string) func(string) string {
	rep := strings.NewReplacer(pairs...)
	return func(v string) string {
		v = rep.Replace(v)
		if m := leftoverRE.FindStringSubmatch(v); m != nil {
			*missing = m[1]
		}
		return v
	}
}

// unmet is why a server that needs the option does not run. In a review
// nobody has answered yet, so a missing answer is no reason there.
func (l *loader) unmet(missing string) error {
	switch {
	case missing == "":
		return nil
	case !slices.ContainsFunc(l.p.Options, func(o Option) bool { return o.Key == missing }):
		return errs.Errorf("it names the option %q, which the plugin does not ask for", missing)
	case l.review:
		return nil
	}
	return errs.Errorf("it needs the option %q; set it with: onlybash plugin configure %s", missing, l.p.ID)
}

// LoadDir reads a plugin straight from a folder, for --plugin-dir and
// validate. The person named the folder, so nothing is recorded or asked.
func LoadDir(t *Tree, data, projectDir string, values Values) (*Plugin, error) {
	p, err := load(t, loadOptions{id: "", data: data, projectDir: projectDir, values: values})
	if err != nil {
		return nil, err
	}
	p.ID = ID(p.Name, InlineMarketplace)
	for i := range p.Hooks {
		p.Hooks[i].PluginID = p.ID
	}
	return p, nil
}

// DataDir is ${CLAUDE_PLUGIN_DATA} for a plugin id, as Claude Code names it.
func DataDir(pluginsRoot, id string) string {
	return filepath.Join(pluginsRoot, "data", regexp.MustCompile(`[^A-Za-z0-9_-]`).ReplaceAllString(id, "-"))
}

// EnsureData creates the data folder when a server, hook or monitor may use it.
func (p *Plugin) EnsureData() error {
	if len(p.Hooks)+len(p.Monitors) > 0 {
		return os.MkdirAll(p.Data, 0o700)
	}
	for _, s := range p.Servers {
		if s.Config.Transport() == mcp.TypeStdio {
			return os.MkdirAll(p.Data, 0o700)
		}
	}
	return nil
}
