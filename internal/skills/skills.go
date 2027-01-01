// Package skills discovers Agent Skills, as Claude Code does: a skill is a
// directory holding a SKILL.md file whose YAML frontmatter names and
// describes it and whose body holds the instructions. The model sees every
// skill's name and description; it loads a skill's body (and any file
// beside it) only when it decides the skill is relevant, so many skills cost
// almost no context. A user can also invoke one as /<name> [arguments].
//
// Skills are found, highest precedence first, in
//
//	~/.onlybash/skills/<name>/SKILL.md     personal
//	~/.claude/skills/<name>/SKILL.md       personal, shared with Claude Code
//	<folder>/.onlybash/skills/<name>/SKILL.md   project (commit it)
//	<folder>/.claude/skills/<name>/SKILL.md     project, shared with Claude Code
//
// where <folder> is the project directory and every folder above it up to
// the top of its repository, the nearest first; and later in the folders
// below it whose files are used (see Below). A command is the older form,
// one Markdown file: commands/<name>.md in the same places, or
// commands/<folder>/<name>.md for /<folder>:<name>. A name found twice keeps
// its first, higher-precedence definition; a skill goes before a command.
package skills

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/frontmatter"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/termtext"
)

// FileName is the skill definition file inside a skill directory.
const FileName = "SKILL.md"

// Limits from the Agent Skills specification.
const (
	MaxNameLen        = 64
	MaxDescriptionLen = 1024
	// MaxListed bounds description and when_to_use together, as in Claude Code.
	MaxListed = 1536
	maxPaths  = 4096
	// shownPaths bounds them in a list.
	shownPaths = 512
	// MaxBodyBytes bounds a skill body loaded into context.
	MaxBodyBytes = 256 << 10
	// maxDocument bounds a SKILL.md or command file.
	maxDocument = 1 << 20
	// maxFiles bounds the supporting files listed for one skill.
	maxFiles = 200
)

// Scope says where a skill was found.
type Scope string

// Scopes, in precedence order.
const (
	// ScopeManaged is the administrator's (see config.SkillRoots).
	ScopeManaged Scope = "managed"
	ScopeUser    Scope = "user"
	ScopeProject Scope = "project"
	// ScopePlugin is a skill or command from an enabled plugin.
	ScopePlugin Scope = "plugin"
	// ScopeMCP is a skill that an MCP server has (see Remote).
	ScopeMCP Scope = "mcp"
)

// Skill is one discovered skill.
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Dir is the skill's directory; supporting files are relative to it.
	Dir   string `json:"dir"`
	Scope Scope  `json:"scope"`
	// Source is the skills root it came from (e.g. ~/.claude/skills).
	Source string `json:"source"`
	// AllowedTools is the frontmatter's allowed-tools: rules for the skill's
	// own commands (see Parts), and otherwise only shown to the model.
	AllowedTools []string `json:"allowed_tools,omitempty"`
	// DisallowedTools is the frontmatter's disallowed-tools: rules that
	// refuse calls for the rest of the turn that uses the skill.
	DisallowedTools []string `json:"disallowed_tools,omitempty"`
	// WhenToUse follows the description where the model reads it.
	WhenToUse string `json:"when_to_use,omitempty"`
	// Arguments are the names of $name placeholders, in the order of the
	// arguments they stand for.
	Arguments []string `json:"arguments,omitempty"`
	// Model and Effort count for the turn in which a person types /<name>.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Paths are the files the skill is for: the model hears of it when one of
	// them is used.
	Paths string `json:"paths,omitempty"`
	// Folder is the folder below the start directory, a slash path, whose
	// skill it is (see Below).
	Folder string `json:"folder,omitempty"`
	// Added is the folder of --add-dir or /add-dir that it comes from.
	Added string `json:"added,omitempty"`
	// Hooks is the frontmatter's hooks as JSON; HooksError says why it cannot
	// be read. A plugin's skill has none.
	Hooks      json.RawMessage `json:"-"`
	HooksError string          `json:"-"`
	// Fork (context: fork) gives the skill to a subagent of its own instead
	// of the conversation; Agent is the subagent's name and Wait
	// (background: false) keeps the turn until it has answered.
	Fork  bool   `json:"fork,omitempty"`
	Agent string `json:"agent,omitempty"`
	Wait  bool   `json:"wait,omitempty"`
	// Unused are the frontmatter's fields that do nothing in OnlyBash.
	Unused []string `json:"unused_fields,omitempty"`
	// ArgumentHint is shown after /<name> in a client's command menu.
	ArgumentHint string `json:"argument_hint,omitempty"`
	// UserInvocable is false when the frontmatter says
	// "user-invocable: false" (model-only skills).
	UserInvocable bool `json:"user_invocable"`
	// ModelInvocable is false with "disable-model-invocation: true" (the
	// skill runs only when the user types /<name>).
	ModelInvocable bool `json:"model_invocable"`
	// Mode is the user's override from /skills (skillOverrides): "" (on),
	// ModeNameOnly, ModeUserOnly or ModeOff.
	Mode string `json:"mode,omitempty"`
	// Plugin names the plugin a skill came from; File is its Markdown file
	// when that is not Dir/SKILL.md (a command). See plugin.go, command.go.
	Plugin string `json:"plugin,omitempty"`
	File   string `json:"file,omitempty"`

	// Misread are the restrictions in the frontmatter that cannot be
	// understood. They restrict all the same.
	Misread []string `json:"-"`

	// Faults are what else is wrong with the file. They restrict nothing.
	Faults []string `json:"-"`

	// Workflow says that /<name> starts a saved workflow script (PRD-081).
	Workflow bool `json:"workflow,omitempty"`

	// Remote is where the files of a ScopeMCP skill are; nil for every other.
	Remote *Remote `json:"-"`

	source pluginSource
	// linkedOut: a link leads out of the project to it. What lies beside its
	// SKILL.md there is not listed.
	linkedOut bool
}

// Root is one directory searched for skills, or for commands.
type Root struct {
	Dir      string
	Scope    Scope
	Commands bool
	// Top is the top of the project a root belongs to; "" for the person's
	// own. A link that leads out of it needs a description of its own.
	Top string
	// Check, when set, says why a file must not be used.
	Check func(file string) error
}

// Roots returns the directories searched for a home and the folders of a
// project (the nearest first, see config.ProjectFolders), highest precedence
// first.
func Roots(onlybashHome, userHome string, project ...string) []Root {
	var roots []Root
	seen := map[string]bool{}
	for _, commands := range []bool{false, true} {
		kind := "skills"
		if commands {
			kind = "commands"
		}
		add := func(sc Scope, top string, dir ...string) {
			d := filepath.Join(append(dir, kind)...)
			if dir[0] != "" && !seen[d] {
				seen[d] = true
				roots = append(roots, Root{Dir: d, Scope: sc, Commands: commands, Top: top})
			}
		}
		add(ScopeUser, "", onlybashHome)
		add(ScopeUser, "", userHome, ".claude")
		for _, f := range project {
			add(ScopeProject, project[len(project)-1], f, ".onlybash")
			add(ScopeProject, project[len(project)-1], f, ".claude")
		}
	}
	return roots
}

// ManagedRoots are the administrator's, in the folder of the managed settings.
// check says why a file is not theirs. They come before those of Roots.
func ManagedRoots(folder string, check func(string) error) (roots []Root) {
	for _, kind := range []string{"skills", "commands"} {
		for _, d := range []string{".onlybash", ".claude"} {
			roots = append(roots, Root{Dir: filepath.Join(folder, d, kind), Scope: ScopeManaged, Commands: kind == "commands", Check: check})
		}
	}
	return roots
}

// Discover loads every skill and command under roots. A malformed one is
// skipped and reported in problems, so one bad file never hides the rest.
func Discover(roots []Root) (found []Skill, problems []error) {
	seen := map[string]bool{}
	for _, root := range roots {
		load := root.skills
		if root.Commands {
			load = root.commands
		}
		list, bad := load()
		problems = append(problems, bad...)
		if root.Check != nil {
			list = slices.DeleteFunc(list, func(s Skill) bool {
				err := root.Check(s.ID())
				if err != nil {
					problems = append(problems, errs.Errorf("%s: %w", s.ID(), err))
				}
				return err != nil
			})
		}
		for _, sk := range list {
			for _, m := range slices.Concat(sk.Misread, sk.Faults) {
				problems = append(problems, errs.Errorf("%s: %s", sk.ID(), m))
			}
			if !seen[sk.Name] {
				seen[sk.Name] = true
				sk.Scope, sk.Source = root.Scope, root.Dir
				found = append(found, sk)
			}
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	return found, problems
}

// Below are the skills of a folder below start, a slash path. One whose name
// is known already gets the folder before it, "apps/web:deploy", and what
// overrides say of either name counts.
func Below(start, folder string, known []Skill, overrides map[string]string) ([]Skill, []error) {
	dir := filepath.Join(start, filepath.FromSlash(folder))
	found, problems := Discover([]Root{
		{Dir: filepath.Join(dir, ".onlybash", "skills"), Scope: ScopeProject, Top: start},
		{Dir: filepath.Join(dir, ".claude", "skills"), Scope: ScopeProject, Top: start},
	})
	found = ApplyOverrides(found, overrides)
	for i := range found {
		found[i].Folder = folder
		if _, dup := Find(known, found[i].Name); dup {
			found[i].Name = folder + ":" + found[i].Name
		}
	}
	return ApplyOverrides(found, overrides), problems
}

// ID is the file that holds the skill.
func (s *Skill) ID() string {
	if s.File != "" {
		return s.File
	}
	return filepath.Join(s.Dir, FileName)
}

func (r Root) skills() (found []Skill, problems []error) {
	entries, err := os.ReadDir(r.Dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, []error{err}
	}
	for _, e := range entries {
		dir := filepath.Join(r.Dir, e.Name())
		if st, err := os.Stat(dir); err != nil {
			if e.Type()&fs.ModeSymlink != 0 && !noSkillByDesign(e.Name()) {
				problems = append(problems, cannotRead(dir, err))
			}
			continue
		} else if !st.IsDir() {
			continue
		}
		switch sk, err := load(dir, r.Top); {
		case err == nil:
			found = append(found, *sk)
		case !errors.Is(err, fs.ErrNotExist):
			problems = append(problems, err)
		default:
			if err := noDocument(dir); err != nil {
				problems = append(problems, err)
			}
		}
	}
	return found, problems
}

// Load reads one skill directory's SKILL.md.
func Load(dir string) (*Skill, error) { return load(dir, "") }

func load(dir, top string) (*Skill, error) {
	path := filepath.Join(dir, FileName)
	sk, err := readSkill(path, top)
	if err != nil {
		return nil, err
	}
	sk.Dir, sk.linkedOut = dir, top != "" && !inside(top, dir)
	if sk.Name == "" {
		sk.Name = filepath.Base(dir)
	}
	sk.Name = NormalName(sk.Name)
	if strings.Contains(sk.Name, ":") || !ValidCommandName(sk.Name) { // as a command's file
		return nil, errs.Errorf("%s: invalid skill name %q (letters, digits, \".\", \"_\" and \"-\", at most %d)", path, sk.Name, MaxNameLen)
	}
	return sk, nil
}

// readSkill reads the document of a skill or a command. As in Claude Code
// the frontmatter is optional and the description falls back to the first
// line, but not for a link that leads out of the project: that line would go
// to the model, from a file nobody meant to be a skill. A header that does
// not end is an error, as what it forbids would be lost.
func readSkill(path, top string) (*Skill, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, err // the caller knows more
	} else if err != nil {
		return nil, cannotRead(path, err)
	}
	if !fi.Mode().IsRegular() {
		return nil, errs.Errorf("%s: not a file", path)
	}
	if fi.Size() > maxDocument {
		return nil, errs.Errorf("%s: %d KiB long, and at most %d KiB are read. Move details into files beside it", path, (fi.Size()+1023)>>10, maxDocument>>10)
	}
	data, err := disk.ReadRegular(path, maxDocument)
	if err != nil {
		return nil, cannotRead(path, err)
	}
	sk, meta, body, err := parse(string(data))
	if err != nil && !errors.Is(err, frontmatter.ErrMissing) {
		return nil, errs.Errorf("%s: %w. Write a line --- below the last field", path, err)
	}
	if sk.Description == "" {
		return nil, errs.Errorf("%s: nothing in it. Write there what to do", path)
	}
	if meta["description"] == "" && top != "" && !inside(top, path) {
		return nil, errs.Errorf("%s: description is required, as this is a link out of the project", path)
	}
	sk.Faults = faults(string(data), meta, body, err)
	return &sk, nil
}

// inside reports whether path, links resolved, is in the folder top.
func inside(top, path string) bool {
	t, err := filepath.EvalSymlinks(top)
	if err != nil {
		return false
	}
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(t, p)
	return err == nil && filepath.IsLocal(rel)
}

// parse reads a document's metadata and its body. Without a readable header
// the whole document is the body, and err says why.
func parse(doc string) (sk Skill, meta map[string]string, body string, err error) {
	meta, body, err = frontmatter.Split(doc)
	if err != nil {
		meta, body = map[string]string{}, doc
	}
	sk = Skill{
		Name:         meta["name"],
		Description:  meta["description"],
		ArgumentHint: termtext.Printable(meta["argument-hint"]),
	}
	misread := func(format string, a ...any) { sk.Misread = append(sk.Misread, fmt.Sprintf(format, a...)) }
	// restricts reports whether a yes or no field has the value that takes
	// something away, or one that nobody can read.
	restricts := func(key string, taking bool) bool {
		v, given := meta[key]
		b, ok := frontmatter.Bool(v)
		if given && !ok {
			misread("%s: %q is not true or false, so it counts as %t", key, v, taking)
		}
		return given && (!ok || b == taking)
	}
	sk.UserInvocable = !restricts("user-invocable", false)
	sk.ModelInvocable = !restricts("disable-model-invocation", true)
	if sk.Description == "" { // as Claude Code: the first line of the prompt
		for _, l := range strings.Split(strings.TrimPrefix(body, "\ufeff"), "\n") {
			if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#")); l != "" {
				sk.Description = l
				break
			}
		}
	}
	sk.Description = oneLine(sk.Description, MaxListed)
	sk.AllowedTools, sk.DisallowedTools = toolRules(meta["allowed-tools"]), toolRules(meta["disallowed-tools"])
	sk.WhenToUse = oneLine(meta["when_to_use"], MaxListed-len([]rune(sk.Description)))
	sk.Paths = oneLine(strings.Join(frontmatter.List(meta["paths"]), ", "), maxPaths)
	sk.Arguments = strings.FieldsFunc(meta["arguments"], func(r rune) bool { return !nameRune(r) && r != '-' })
	if m := oneLine(meta["model"], 200); !strings.EqualFold(m, "inherit") {
		sk.Model = m
	}
	sk.Fork = strings.EqualFold(strings.TrimSpace(meta["context"]), "fork")
	if sk.Fork {
		sk.Agent = oneLine(meta["agent"], MaxNameLen*2)
		background, ok := frontmatter.Bool(meta["background"])
		sk.Wait = ok && !background
	}
	for key, v := range meta {
		switch key {
		case "context", "agent", "background":
			if _, ok := frontmatter.Bool(v); sk.Fork && (ok || key != "background") {
				continue
			}
			key += ": " + v
		case "name", "description", "argument-hint", "user-invocable", "disable-model-invocation",
			"allowed-tools", "disallowed-tools", "when_to_use", "paths", "arguments", "model":
			continue
		case "hooks":
			hooks, err := frontmatter.Nested(doc, "hooks")
			if sk.Hooks = hooks; err != nil {
				sk.HooksError = "hooks: " + err.Error()
			}
			continue
		case "effort":
			if e := strings.ToLower(strings.TrimSpace(v)); slices.Contains(efforts, e) {
				sk.Effort = e
				continue
			}
			key += ": " + v
		}
		sk.Unused = append(sk.Unused, oneLine(key, 80))
	}
	sort.Strings(sk.Unused)
	if v := meta["disallowed-tools"]; strings.HasPrefix(v, "[") != strings.HasSuffix(v, "]") || strings.Count(v, "(") != strings.Count(v, ")") {
		misread("disallowed-tools: %q is not complete, so no tool is allowed", v)
		sk.DisallowedTools = []string{"*"}
	}
	return sk, meta, body, err
}

// efforts are the values of the effort field.
var efforts = []string{"low", "medium", "high", "xhigh", "max"}

// oneLine is at most most characters of s, fit for a line of a terminal.
func oneLine(s string, most int) string {
	s = termtext.Printable(strings.Join(strings.Fields(s), " "))
	if r := []rune(s); len(r) > most {
		s = string(r[:most])
	}
	return s
}

// toolRules reads allowed-tools and disallowed-tools: tool names and rules between commas or
// blanks. What is in a rule's parentheses is its own: Bash(gh pr *).
func toolRules(v string) (rules []string) {
	depth, start := 0, 0
	add := func(end int) {
		f := strings.Trim(v[start:end], "[] \n")
		if len(f) > 1 && (f[0] == '"' || f[0] == '\'') {
			f = strings.Trim(f, f[:1])
		}
		if f != "" {
			rules = append(rules, f)
		}
		start = end + 1
	}
	for i := range len(v) {
		switch v[i] {
		case '(':
			depth++
		case ')':
			depth = max(0, depth-1)
		case ',', ' ', '\n':
			if depth == 0 {
				add(i)
			}
		}
	}
	if start < len(v) {
		add(len(v))
	}
	return rules
}

// Body returns the skill's instructions: its document without the
// frontmatter, a plugin's variables filled in.
func (s Skill) Body() (string, error) {
	body, err := s.document()
	if err != nil {
		return "", err
	}
	return strings.NewReplacer(s.source.vars...).Replace(body), nil
}

// document is Body as it is written.
func (s Skill) document() (string, error) {
	if s.Remote != nil {
		return "", errs.Errorf("%s is a skill of an MCP server", s.Name)
	}
	var body string
	if s.source.inline != nil {
		body = *s.source.inline
	} else {
		path := s.File
		if path == "" {
			path = filepath.Join(s.Dir, FileName)
		}
		data, err := disk.ReadRegular(path, maxDocument)
		if err != nil {
			return "", err
		}
		_, _, body, _ = parse(string(data))
	}
	if len(body) > MaxBodyBytes {
		body = body[:MaxBodyBytes] + "\n… (truncated)"
	}
	return strings.TrimSpace(body), nil
}

// Files lists the skill's supporting files (relative paths, SKILL.md
// excluded), so the model knows what it can load next.
func (s Skill) Files() []string {
	if s.Remote != nil {
		return s.Remote.Files
	}
	if s.File != "" {
		return nil // a command is one file; its neighbours are other commands
	}
	if s.linkedOut {
		return nil
	}
	// The folder can be a link, which WalkDir does not follow; links in it
	// are named and not followed.
	dir, err := filepath.EvalSymlinks(s.Dir)
	if err != nil {
		return nil
	}
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if len(out) >= maxFiles {
			return filepath.SkipAll
		}
		if err != nil {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && p != dir {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if rel != FileName {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

// ReadFile reads a supporting file, confined to the skill directory.
func (s Skill) ReadFile(rel string) (string, error) {
	if s.File != "" || s.Remote != nil {
		return "", errs.Errorf("%q has no supporting files", s.Name)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errs.Errorf("%q is outside the skill directory", rel)
	}
	root, err := filepath.EvalSymlinks(s.Dir)
	if err != nil {
		return "", err
	}
	full, err := filepath.EvalSymlinks(filepath.Join(s.Dir, clean))
	if err != nil {
		return "", err
	}
	if r, err := filepath.Rel(root, full); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", errs.Errorf("%q is outside the skill directory", rel)
	}
	data, err := disk.ReadRegular(full, 64<<20)
	if err != nil {
		return "", err
	}
	if len(data) > MaxBodyBytes {
		return string(data[:MaxBodyBytes]) + "\n… (truncated)", nil
	}
	return string(data), nil
}

var nameRE = lazyregexp.New(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidName reports a name as the Agent Skills specification has it.
func ValidName(n string) bool { return len(n) <= MaxNameLen && nameRE.MatchString(n) }

// Find returns the skill named name.
//
//go:noinline
func Find(all []Skill, name string) (Skill, bool) {
	name = NormalName(name)
	for _, s := range all {
		if s.Name == name {
			return s, true
		}
	}
	return Skill{}, false
}
