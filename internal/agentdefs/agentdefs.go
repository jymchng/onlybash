// Package agentdefs reads agent definition files: Markdown with a YAML
// header that describes a subagent (PRD-066), in Claude Code's format.
//
// A project's file is untrusted input. A definition is only a description:
// the server narrows the parent's tools and permission mode by it and never
// widens them.
package agentdefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/frontmatter"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/rulecheck"
)

const (
	maxFiles       = 200      // definitions per root
	maxEntries     = 5000     // files and folders looked at per root
	maxDepth       = 3        // folders below a root
	maxFileBytes   = 64 << 10 // one file
	maxPromptBytes = 32 << 10 // its instructions
	maxDescription = 1536     // characters of one description in List, as for skills

	// AdviceTokens is from where the list is called long, as in Claude Code.
	// Later agents are then listed by name only: a repository could otherwise
	// fill each request.
	AdviceTokens = 15_000
	maxListBytes = AdviceTokens * 4
)

// Scope says who wrote a definition.
type Scope string

const (
	ScopeManaged Scope = "managed" // the administrator's (see config.AgentRoots)
	ScopeUser    Scope = "user"
	ScopeProject Scope = "project"
	ScopePlugin  Scope = "plugin"
	ScopeFlag    Scope = "flag" // --agents: the person's, like ScopeUser
	ScopeBuiltin Scope = "built-in"
)

// Root is one folder searched for definitions.
type Root struct {
	// Base, when set, is a folder no link may lead out of; Dir is then
	// relative to it. Without it Dir is the limit.
	Base string
	Dir  string
	// Scope is recorded in each definition. Only ScopeUser is trusted to
	// choose a provider.
	Scope Scope
	// Added is the folder of --add-dir that it belongs to.
	Added string
	// Check, when set, says why a file must not be used.
	Check func(file string) error
	// Prefix is put before each name ("plugin:" gives "plugin:reviewer").
	Prefix string
	// Files, when set, are the only files read, relative to Dir.
	Files []string
	// Expand, when set, fills in a plugin's variables in the instructions.
	Expand *strings.Replacer
}

// PluginRoots are the agent files of plugins (PRD-069): "plugin:name".
func PluginRoots(list []*plugins.Plugin) []Root {
	var roots []Root
	for _, p := range list {
		r := Root{Dir: p.Root, Scope: ScopePlugin, Prefix: p.Name + ":"}
		var vars []string
		for _, a := range p.Agents {
			r.Files = append(r.Files, filepath.FromSlash(a.Path))
			vars = a.Vars
		}
		if len(r.Files) > 0 {
			r.Expand = strings.NewReplacer(vars...)
			roots = append(roots, r)
		}
	}
	return roots
}

//go:noinline
func (r Root) path() string { return filepath.Join(r.Base, r.Dir) }

// Roots are the folders searched, first match wins: the person's before the
// project's, so a repository cannot replace a person's own agent. project are
// its folders, the nearest first (see config.ProjectFolders).
func Roots(onlybashHome, userHome string, project ...string) []Root {
	var roots []Root
	add := func(r Root) {
		for _, have := range roots {
			if have.path() == r.path() {
				return
			}
		}
		roots = append(roots, r)
	}
	if onlybashHome != "" {
		add(Root{Dir: filepath.Join(onlybashHome, "agents"), Scope: ScopeUser})
	}
	if userHome != "" {
		add(Root{Dir: filepath.Join(userHome, ".claude", "agents"), Scope: ScopeUser})
	}
	for _, f := range project {
		if f == "" {
			continue
		}
		for _, d := range []string{".onlybash", ".claude"} {
			add(Root{Base: f, Dir: filepath.Join(d, "agents"), Scope: ScopeProject})
		}
	}
	return roots
}

// ManagedRoots are the administrator's, in the folder of the managed settings.
// check says why a file is not theirs. They come before those of Roots.
func ManagedRoots(folder string, check func(string) error) (roots []Root) {
	for _, d := range []string{".onlybash", ".claude"} {
		roots = append(roots, Root{Base: folder, Dir: filepath.Join(d, "agents"), Scope: ScopeManaged, Check: check})
	}
	return roots
}

// AddedRoots are the agents of folders that a person named with --add-dir or
// /add-dir. They come after those of Roots.
func AddedRoots(folders []string) (roots []Root) {
	for _, f := range folders {
		for _, r := range Roots("", "", f) {
			r.Added = f
			roots = append(roots, r)
		}
	}
	return roots
}

// Trusted reports whether what the definition asks for needs no yes of the
// person: it is their own, or the administrator's.
func (d *Definition) Trusted() bool {
	return d.Scope == ScopeUser || d.Scope == ScopeFlag || d.Scope == ScopeManaged
}

// Definition is one agent file.
type Definition struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Scope       Scope  `json:"scope"`
	Path        string `json:"path"`
	// Added is the folder of --add-dir or /add-dir that it comes from.
	Added string `json:"added,omitempty"`
	// Tools are the tools it may use, by OnlyBash's names where one
	// exists; nil allows what the parent has.
	Tools []string `json:"tools,omitempty"`
	// DisallowedTools are deny rules, e.g. "bash" or "Bash(git push *)".
	DisallowedTools []string `json:"disallowed_tools,omitempty"`
	// PermissionMode is a ceiling, not a grant.
	PermissionMode core.PermissionMode `json:"permission_mode,omitempty"`
	Model          string              `json:"model,omitempty"`
	Effort         string              `json:"effort,omitempty"`
	Isolation      string              `json:"isolation,omitempty"`
	// MaxTurns ends the agent after so many turns; 0 is no limit.
	MaxTurns int `json:"max_turns,omitempty"`
	// AutoCompactWindow lowers the window it is compacted in; 0 leaves it.
	AutoCompactWindow int `json:"auto_compact_window,omitempty"`
	// CacheTTL is how long a provider keeps its prompt: 5m or 1h.
	CacheTTL string `json:"cache_ttl,omitempty"`
	// Skills are loaded before its first turn.
	Skills []string `json:"skills,omitempty"`
	// MCPServers are names of configured servers.
	MCPServers []string `json:"mcp_servers,omitempty"`
	// Servers are written out in the file, for this agent alone. Those of a
	// project's file wait for an approval (config.CheckAgentServers).
	Servers map[string]mcp.ServerConfig `json:"-"`
	// Memory says where the notes of its own are: user, project or local.
	Memory string `json:"memory,omitempty"`
	// Agents are the subagents it may start when it is the main
	// conversation's agent: Agent(a, b) in tools.
	Agents []string `json:"agents,omitempty"`
	// InitialPrompt goes before the first prompt of a conversation that runs
	// as it.
	InitialPrompt string `json:"initial_prompt,omitempty"`
	// OmitClaudeMd leaves out the instruction files.
	OmitClaudeMd bool   `json:"omit_claude_md,omitempty"`
	Color        string `json:"color,omitempty"`
	// Warnings are fields without effect.
	Warnings []string `json:"warnings,omitempty"`
	// Hooks is the header's hooks as JSON; HooksError says why it cannot be
	// read.
	Hooks      json.RawMessage `json:"-"`
	HooksError string          `json:"-"`
	// Prompt is the file's body.
	Prompt string `json:"-"`
}

// Problem is a file that could not be used.
type Problem struct {
	// Name is the agent it would have defined.
	Name  string `json:"name"`
	Path  string `json:"path"`
	Error string `json:"error"`
}

func (p Problem) String() string { return p.Path + ": " + p.Error }

// Set is what Discover found.
type Set struct {
	Definitions []Definition
	Problems    []Problem
}

// Find returns the definition of a name (case ignored). A name whose file
// is invalid is an error: running it without the restrictions the file asks
// for would be worse than not running it.
func (s Set) Find(name string) (*Definition, error) {
	for i := range s.Definitions {
		if strings.EqualFold(s.Definitions[i].Name, name) {
			return &s.Definitions[i], nil
		}
	}
	for _, p := range s.Problems {
		if p.Name != "" && strings.EqualFold(p.Name, name) {
			return nil, errs.Errorf("the agent file %s cannot be used: %s", p.Path, p.Error)
		}
	}
	return nil, nil
}

// Discover reads the definitions under roots, sorted by name. The first
// file of a name wins, also when it is invalid.
func Discover(roots []Root) Set {
	var set Set
	seen := map[string]bool{}
	for _, r := range roots {
		r.read(&set, seen)
	}
	sort.SliceStable(set.Definitions, func(i, j int) bool { return set.Definitions[i].Name < set.Definitions[j].Name })
	return set
}

func (r Root) open() (*os.Root, error) {
	if r.Base == "" {
		return os.OpenRoot(r.Dir)
	}
	base, err := os.OpenRoot(r.Base)
	if err != nil {
		return nil, err
	}
	defer base.Close()
	return base.OpenRoot(r.Dir)
}

func (r Root) read(set *Set, seen map[string]bool) {
	root, err := r.open()
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		set.Problems = append(set.Problems, Problem{Path: r.path(), Error: err.Error()})
		return
	}
	defer root.Close()
	if len(r.Files) > 0 {
		for i, p := range r.Files {
			if i == maxFiles {
				set.Problems = append(set.Problems, Problem{Path: r.path(), Error: fmt.Sprintf("more than %d agent files; the rest is not read", maxFiles)})
				return
			}
			r.add(set, seen, root, p)
		}
		return
	}
	files, entries := 0, 0
	_ = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if entries++; entries > maxEntries {
			set.Problems = append(set.Problems, Problem{Path: r.path(), Error: fmt.Sprintf("more than %d files and folders; the rest is not read", maxEntries)})
			return fs.SkipAll
		}
		if err != nil {
			set.Problems = append(set.Problems, Problem{Path: filepath.Join(r.path(), filepath.FromSlash(p)), Error: err.Error()})
			return nil
		}
		if d.IsDir() {
			if p != "." && strings.Count(p, "/") >= maxDepth {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".md") {
			return nil
		}
		if files++; files > maxFiles {
			set.Problems = append(set.Problems, Problem{Path: r.path(), Error: fmt.Sprintf("more than %d agent files; the rest is not read", maxFiles)})
			return fs.SkipAll
		}
		r.add(set, seen, root, filepath.FromSlash(p))
		return nil
	})
}

// add reads one file, unless its name is taken.
func (r Root) add(set *Set, seen map[string]bool, root *os.Root, file string) {
	full := filepath.Join(r.path(), file)
	if r.Check != nil {
		if err := r.Check(full); err != nil { // and its name is free
			set.Problems = append(set.Problems, Problem{Path: full, Error: err.Error()})
			return
		}
	}
	def, err := load(root, file)
	if def.Name == "" {
		def.Name = strings.TrimSuffix(filepath.Base(file), ".md")
	}
	name := r.Prefix + def.Name
	key := strings.ToLower(name)
	if seen[key] {
		return
	}
	seen[key] = true
	if err != nil {
		set.Problems = append(set.Problems, Problem{Name: name, Path: full, Error: err.Error()})
		return
	}
	def.Name, def.Path, def.Scope, def.Added = name, full, r.Scope, r.Added
	if r.Scope == ScopePlugin && (def.Hooks != nil || def.HooksError != "") { // as in Claude Code
		def.Hooks, def.HooksError = nil, ""
		def.Warnings = append(def.Warnings, "the field \"hooks\" has no effect in a plugin's agent; a plugin has its hooks in hooks/hooks.json")
	}
	if r.Scope == ScopePlugin {
		def.InitialPrompt = "" // as in Claude Code
		if len(def.Servers) > 0 {
			def.Servers = nil
			def.Warnings = append(def.Warnings, "a server written out in \"mcpServers\" has no effect in a plugin's agent; a plugin has its servers in .mcp.json")
		}
	}
	if r.Expand != nil {
		def.Prompt = r.Expand.Replace(def.Prompt)
	}
	set.Definitions = append(set.Definitions, def)
}

func load(root *os.Root, name string) (Definition, error) {
	text, truncated, err := memory.ReadRegular(root, name, maxFileBytes)
	if err != nil {
		return Definition{}, err
	}
	def, err := Parse(text)
	if truncated {
		return def, errs.Errorf("larger than %d KiB", maxFileBytes>>10)
	}
	return def, err
}

var nameRE = lazyregexp.New(`^[A-Za-z0-9_-]{1,256}$`)

// Parse reads one file. With an error, the result has at most the name.
func Parse(text string) (Definition, error) {
	meta, body, err := frontmatter.Split(text)
	if err != nil {
		return Definition{}, err
	}
	def := Definition{Name: meta["name"]}
	if !nameRE.MatchString(def.Name) {
		def.Name = ""
		return def, errors.New("name is required: letters, digits, - and _, at most 256")
	}
	if err := checkRestrictions(text); err != nil {
		return Definition{Name: def.Name}, err
	}
	if def, err = define(def.Name, meta, body); err != nil {
		return def, err
	}
	if def.Hooks, err = frontmatter.Nested(text, "hooks"); err != nil {
		def.HooksError = "hooks: " + err.Error()
	}
	if _, ok := meta["experimental"]; ok {
		def.readExperimental(frontmatter.Nested(text, "experimental"))
	}
	if writtenOut(meta["mcpServers"]) {
		def.readServers(frontmatter.Nested(text, "mcpServers"))
	}
	return def, nil
}

// define makes a definition of its fields. With an error it has only the name.
func define(name string, meta map[string]string, body string) (def Definition, err error) {
	def.Name = name
	bad := func(err error) (Definition, error) { return Definition{Name: name}, err }
	if def.Description = oneLine(meta["description"]); def.Description == "" {
		return bad(errors.New("description is required"))
	}
	if n := utf8.RuneCountInString(def.Description); n > maxDescription {
		def.Warnings = append(def.Warnings, fmt.Sprintf("the description has %d characters; the model sees the first %d", n, maxDescription))
	}
	if raw, ok := meta["tools"]; ok {
		if def.Tools, def.Agents, err = parseTools(raw); err != nil {
			return bad(err)
		}
	}
	if raw, ok := meta["disallowedTools"]; ok {
		var dead []string
		if def.DisallowedTools, dead, err = parseDisallowed(raw); err != nil {
			return bad(err)
		}
		def.Warnings = append(def.Warnings, dead...)
	}
	if raw, ok := meta["permissionMode"]; ok {
		mode, valid := core.ParsePermissionMode(raw)
		if !valid || mode == "" {
			return bad(errs.Errorf("permissionMode %q: use default, manual, acceptEdits, plan, auto, dontAsk or bypassPermissions", raw))
		}
		def.PermissionMode = mode
	}
	warn := func(format string, args ...any) { def.Warnings = append(def.Warnings, fmt.Sprintf(format, args...)) }
	def.Model = meta["model"]
	if e := meta["effort"]; e != "" {
		if def.Effort, _ = model.ReadEffort(e); def.Effort == "" {
			warn("effort %q is ignored: %s", e, model.EffortProblem(e))
		}
	}
	switch i := strings.ToLower(meta["isolation"]); i {
	case "", "worktree", "none":
		def.Isolation = i
	default:
		warn("isolation %q is not worktree or none; ignored", i)
	}
	if raw, ok := meta["maxTurns"]; ok {
		// A limit that cannot be read must not become none.
		if def.MaxTurns, err = strconv.Atoi(raw); err != nil || def.MaxTurns < 1 {
			return bad(errs.Errorf("maxTurns %q is not a number above 0", cut(raw, 80)))
		}
	}
	if raw, ok := meta["autoCompactWindow"]; ok {
		if n, err := strconv.Atoi(raw); err == nil && n >= minCompactWindow {
			def.AutoCompactWindow = n
		} else {
			warn("autoCompactWindow %q is not a number of tokens from %d; ignored", cut(raw, 80), minCompactWindow)
		}
	}
	def.Skills = names(meta["skills"])
	if raw := meta["mcpServers"]; !writtenOut(raw) { // else see readServers
		def.MCPServers = names(raw)
	}
	switch v := strings.ToLower(meta["memory"]); v {
	case "", "user", "project", "local":
		def.Memory = v
	default:
		warn("memory %q is not user, project or local; ignored", cut(v, 80))
	}
	if raw, ok := meta["omitClaudeMd"]; ok {
		var known bool
		if def.OmitClaudeMd, known = frontmatter.Bool(raw); !known {
			warn("omitClaudeMd %q is not true or false; ignored", cut(raw, 80))
		}
	}
	switch v := strings.ToLower(meta["color"]); v {
	case "", "red", "blue", "green", "yellow", "purple", "orange", "pink", "cyan":
		def.Color = v
	default:
		warn("color %q is not red, blue, green, yellow, purple, orange, pink or cyan; ignored", cut(v, 80))
	}
	var unknown []string
	for k := range meta {
		switch k {
		case "name", "description", "tools", "disallowedTools", "permissionMode", "model", "effort", "isolation", "background", "color",
			"maxTurns", "skills", "mcpServers", "memory", "omitClaudeMd", "hooks", "initialPrompt",
			"autoCompactWindow", "experimental":
		default:
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	for _, k := range unknown {
		warn("the field %q has no effect", k)
	}
	def.InitialPrompt = strings.TrimSpace(meta["initialPrompt"])
	def.Prompt = strings.TrimSpace(body)
	if len(def.Prompt) > maxPromptBytes {
		def.Prompt = cut(def.Prompt, maxPromptBytes) + "\n… (truncated)"
		warn("the instructions are longer than %d KiB; the rest is left out", maxPromptBytes>>10)
	}
	return def, nil
}

// minCompactWindow is the smallest autoCompactWindow, as in Claude Code.
const minCompactWindow = 100_000

// readExperimental reads the options that Claude Code calls experimental: of
// those it documents cacheTtl for an agent.
func (d *Definition) readExperimental(raw json.RawMessage, err error) {
	var fields map[string]any
	if err != nil || json.Unmarshal(raw, &fields) != nil {
		d.Warnings = append(d.Warnings, "experimental cannot be read; ignored")
		return
	}
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		switch v, _ := fields[k].(string); {
		case k != "cacheTtl":
			d.Warnings = append(d.Warnings, fmt.Sprintf("experimental: %q has no effect", cut(k, 80)))
		case v == "5m" || v == "1h":
			d.CacheTTL = v
		default:
			d.Warnings = append(d.Warnings, "experimental: cacheTtl is not 5m or 1h; ignored")
		}
	}
}

// names reads a list of names in any form: [a, b], "- a" lines, or a, b.
func names(raw string) []string {
	if !strings.HasPrefix(raw, "[") {
		raw = "[" + raw + "]"
	}
	return frontmatter.List(raw)
}

// writtenOut reports whether mcpServers has more than names: "slack: …".
func writtenOut(raw string) bool {
	return strings.Contains(raw, ": ") || strings.HasSuffix(raw, ":") || strings.Contains(raw, ":,") || strings.ContainsAny(raw, "{}")
}

// restricting are the fields that take something away. A mistake in one
// makes the file invalid instead of silently giving the agent more.
var restricting = map[string]string{
	"tools": "tools", "allowedtools": "tools", "disallowedtools": "disallowedTools", "permissionmode": "permissionMode",
}

func restrictingField(line string) (field, exact string) {
	k, _, ok := strings.Cut(line, ":")
	if !ok {
		return "", ""
	}
	field = strings.Trim(strings.TrimSpace(k), `"'`)
	return field, restricting[strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(field))]
}

// checkRestrictions finds what frontmatter.Split passes over in a
// restricting field: another spelling, wrong indentation, a second value,
// or lines that are not part of its list.
func checkRestrictions(text string) error {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	head, _, _ := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---")
	current, block := "", "" // the restricting field being read; its or another field's value form
	count := map[string]int{}
	for _, line := range strings.Split(head, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indented := line[0] == ' ' || line[0] == '\t'
		item := strings.HasPrefix(trimmed, "- ")
		if indented || (item && block == "list") || block == "flow" && trimmed[0] == ']' {
			if block == "flow" {
				continue // items sees whether the list is closed
			}
			switch {
			case current != "" && (block == "" || block == "list" && !item):
				return errs.Errorf("%s: cannot read the line %q", current, cut(trimmed, 80))
			case current == "" && block == "":
				if _, want := restrictingField(trimmed); want != "" {
					return errs.Errorf("%s must not be indented", want)
				}
			}
			continue
		}
		field, want := restrictingField(line)
		if field == "" {
			if current != "" {
				return errs.Errorf("%s: cannot read the line %q", current, cut(trimmed, 80))
			}
			continue
		}
		if want != "" {
			if strings.TrimSpace(line[:strings.IndexByte(line, ':')]) != want {
				return errs.Errorf("unknown field %q: did you mean %s?", field, want)
			}
			if count[want]++; count[want] > 1 {
				return errs.Errorf("%s is given twice", want)
			}
		}
		current = want
		_, v, _ := strings.Cut(line, ":")
		switch v = frontmatter.Clean(strings.TrimSpace(v)); {
		case v == "":
			block = "list"
		case strings.Trim(v, "|>+-") == "":
			block = "text"
		case v[0] == '[' && !strings.HasSuffix(v, "]"):
			block = "flow"
		default:
			block = ""
		}
	}
	return nil
}

// items splits a comma or space separated value, an inline list or a joined
// "- item" list. Separators in parentheses are part of a rule.
func items(field, raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	inline := strings.HasPrefix(raw, "[")
	if inline != strings.HasSuffix(raw, "]") {
		return nil, errs.Errorf("%s: the list is not closed", field)
	}
	if inline {
		raw = strings.TrimSpace(raw[1 : len(raw)-1])
	}
	if strings.HasSuffix(raw, ",") {
		return nil, errs.Errorf("%s ends with a comma", field)
	}
	var out []string
	depth, start := 0, 0
	add := func(s string) {
		if s = strings.TrimSpace(s); inline {
			s = strings.Trim(s, `"'`)
		}
		if s != "" {
			out = append(out, s)
		}
	}
	for i, c := range raw {
		switch {
		case c == '(':
			depth++
		case c == ')':
			depth--
		case depth == 0 && (c == ',' || unicode.IsSpace(c)):
			add(raw[start:i])
			start = i + utf8.RuneLen(c)
		}
	}
	add(raw[start:])
	if depth != 0 {
		return nil, errs.Errorf("%s: unbalanced parentheses", field)
	}
	if len(out) == 0 {
		return nil, errs.Errorf("%s is empty: name tools, or leave the field out", field)
	}
	return out, nil
}

var (
	typesRE = lazyregexp.New(`(?i)^(?:agent|task)\(([^()\n]+)\)$`)

	toolRE = lazyregexp.New(`^[A-Za-z0-9_.-]+\*?$`)
	ruleRE = lazyregexp.New(`^([A-Za-z0-9_.*-]+)(\([^\n]+\))?$`)
)

// aliases are Claude Code's tool names that differ from OnlyBash's by more
// than case.
var aliases = map[string][]string{
	"edit":            {"edit", "write"}, // Edit covers every file change
	"multiedit":       {"edit", "write"},
	"webfetch":        {"web_fetch"},
	"websearch":       {"web_search"},
	"todowrite":       {"todo_write"},
	"agent":           {"task"},
	"taskcreate":      {"task_create"},
	"croncreate":      {"reminder"},
	"crondelete":      {"reminder"},
	"cronlist":        {"reminder"},
	"schedulewakeup":  {"reminder"},
	"taskget":         {"task_get"},
	"tasklist":        {"task_list"},
	"taskupdate":      {"task_update"},
	"askuserquestion": {"ask_user_question"},
	"exitplanmode":    {"exit_plan_mode"},
	"enterplanmode":   {"enter_plan_mode"},
	"enterworktree":   {"enter_worktree"},
	"exitworktree":    {"exit_worktree"},
	"bashoutput":      {"shell_output"},
	"taskoutput":      {"shell_output"},
	"killshell":       {"kill_shell"},
	"killbash":        {"kill_shell"},
	"taskstop":        {"kill_shell"},
	// Not a tool: bash outside the sandbox, for disallowedTools (PRD-061).
	// The permission rules know this spelling only.
	"bashunsandboxed":  {"BashUnsandboxed"},
	"bash_unsandboxed": {"BashUnsandboxed"},
}

// canonical is a tool's OnlyBash name or names. MCP names keep their case.
func canonical(name string) []string {
	if strings.HasPrefix(name, "mcp__") {
		return []string{name}
	}
	name = strings.ToLower(name)
	if to := aliases[name]; to != nil {
		return to
	}
	return []string{name}
}

func appendNew(list []string, more ...string) []string {
	for _, m := range more {
		if !slices.Contains(list, m) {
			list = append(list, m)
		}
	}
	return list
}

func parseTools(raw string) (out, agents []string, err error) {
	names, err := items("tools", raw)
	if err != nil {
		return nil, nil, err
	}
	types := typesRE.FindStringSubmatch
	all := false
	for _, n := range names {
		switch {
		case n == "*":
			all = true // everything the parent has
		case types(n) != nil:
			more, err := items("tools", types(n)[1])
			if err != nil {
				return nil, nil, err
			}
			out, agents = appendNew(out, "task"), appendNew(agents, more...)
		case strings.Contains(n, "("):
			return nil, nil, errs.Errorf("tools: %q: name whole tools here; put a rule such as Bash(git push *) in disallowedTools", cut(n, 80))
		case !toolRE.MatchString(n) || strings.HasSuffix(n, "*") && !strings.HasPrefix(n, "mcp__"):
			return nil, nil, errs.Errorf("tools: %q is not a tool name", cut(n, 80))
		default:
			out = appendNew(out, canonical(n)...)
		}
	}
	if all {
		return nil, agents, nil
	}
	return out, agents, nil
}

// deadRule begins the warning about a disallowedTools rule that can never
// match.
const deadRule = "disallowedTools: "

// DeadRules are the warnings about rules in disallowedTools that can never
// match, each beginning with the rule.
func (d Definition) DeadRules() []string {
	var out []string
	for _, w := range d.Warnings {
		if rest, ok := strings.CutPrefix(w, deadRule); ok {
			out = append(out, rest)
		}
	}
	return out
}

func parseDisallowed(raw string) (out, warnings []string, err error) {
	rules, err := items("disallowedTools", raw)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range rules {
		m := ruleRE.FindStringSubmatch(r)
		if m == nil || strings.Contains(m[1], "*") && m[2] != "" {
			return nil, nil, errs.Errorf("disallowedTools: %q is not a tool name or rule", cut(r, 80))
		}
		names := canonical(m[1])
		if why := rulecheck.Check("deny", names[0]+m[2]); why != "" {
			warnings = append(warnings, deadRule+cut(r, 80)+" "+why)
		}
		if m[2] == "" {
			out = appendNew(out, names...)
			continue
		}
		for _, n := range names {
			switch n {
			case "bash", "BashUnsandboxed", "read", "view_image", "edit", "write", "web_fetch", "web_search":
				out = appendNew(out, n+m[2])
			default:
				return nil, nil, errs.Errorf("disallowedTools: %q: rules in parentheses work for Bash, BashUnsandboxed, Read, Edit, Write, WebFetch and WebSearch only", cut(r, 80))
			}
		}
	}
	return out, warnings, nil
}

// line describes a definition to the model.
func (d *Definition) line() string {
	desc := []rune(d.Description)
	if len(desc) > maxDescription {
		desc = append(desc[:maxDescription-1], '…')
	}
	return "- " + d.Name + ": " + string(desc) + "\n"
}

// ListTokens is about what the lines of these definitions cost with every
// request, were none of them shortened.
func ListTokens(defs []Definition) int {
	n := 0
	for i := range defs {
		n += len(defs[i].line())
	}
	return (n + 3) / 4
}

// List describes the definitions to the model, one line each; "" without
// any. When it gets long, the rest has its names only.
func List(defs []Definition) string {
	if len(defs) == 0 {
		return ""
	}
	var b strings.Builder
	long := false
	for i := range defs {
		line := defs[i].line()
		if long = long || b.Len()+len(line) > maxListBytes; long {
			line = "- " + defs[i].Name + "\n"
		}
		if b.Len()+len(line) > 2*maxListBytes {
			fmt.Fprintf(&b, "(%d more not shown)\n", len(defs)-i)
			break
		}
		b.WriteString(line)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// oneLine puts file text on one line without control or invisible
// characters.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r) || unicode.IsControl(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// cut is at most n bytes of s, whole characters only.
//
//go:noinline
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
