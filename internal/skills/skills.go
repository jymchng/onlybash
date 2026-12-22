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
//	<project>/.onlybash/skills/<name>/SKILL.md   project (commit it)
//	<project>/.claude/skills/<name>/SKILL.md     project, shared with Claude Code
//
// A name found twice keeps its first, higher-precedence definition.
package skills

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// FileName is the skill definition file inside a skill directory.
const FileName = "SKILL.md"

// Limits from the Agent Skills specification.
const (
	MaxNameLen        = 64
	MaxDescriptionLen = 1024
	// MaxBodyBytes bounds a skill body loaded into context.
	MaxBodyBytes = 256 << 10
	// maxFiles bounds the supporting files listed for one skill.
	maxFiles = 200
)

// Scope says where a skill was found.
type Scope string

// Scopes, in precedence order.
const (
	ScopeUser    Scope = "user"
	ScopeProject Scope = "project"
	// ScopePlugin is a skill or command from an enabled plugin.
	ScopePlugin Scope = "plugin"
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
	// AllowedTools is the frontmatter's allowed-tools, informational.
	AllowedTools []string `json:"allowed_tools,omitempty"`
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
	// when that is not Dir/SKILL.md (a plugin's command). See plugin.go.
	Plugin string `json:"plugin,omitempty"`
	File   string `json:"file,omitempty"`

	source pluginSource
}

// Root is one directory searched for skills.
type Root struct {
	Dir   string
	Scope Scope
}

// Roots returns the directories searched for a home and an optional
// project directory, highest precedence first.
func Roots(onlybashHome, userHome, projectDir string) []Root {
	var roots []Root
	add := func(dir string, sc Scope) {
		if dir == "" {
			return
		}
		for _, r := range roots {
			if filepath.Clean(r.Dir) == filepath.Clean(dir) {
				return
			}
		}
		roots = append(roots, Root{Dir: dir, Scope: sc})
	}
	if onlybashHome != "" {
		add(filepath.Join(onlybashHome, "skills"), ScopeUser)
	}
	if userHome != "" {
		add(filepath.Join(userHome, ".claude", "skills"), ScopeUser)
	}
	if projectDir != "" {
		add(filepath.Join(projectDir, ".onlybash", "skills"), ScopeProject)
		add(filepath.Join(projectDir, ".claude", "skills"), ScopeProject)
	}
	return roots
}

// Discover loads every skill under roots. A malformed skill is skipped and
// reported in problems, so one bad file never hides the rest.
func Discover(roots []Root) (found []Skill, problems []error) {
	seen := map[string]bool{}
	for _, root := range roots {
		entries, err := os.ReadDir(root.Dir)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				problems = append(problems, err)
			}
			continue
		}
		for _, e := range entries {
			dir := filepath.Join(root.Dir, e.Name())
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				continue
			}
			sk, err := Load(dir)
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					problems = append(problems, err)
				}
				continue
			}
			if seen[sk.Name] {
				continue
			}
			seen[sk.Name] = true
			sk.Scope, sk.Source = root.Scope, root.Dir
			found = append(found, *sk)
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	return found, problems
}

// Load reads one skill directory's SKILL.md frontmatter.
func Load(dir string) (*Skill, error) {
	path := filepath.Join(dir, FileName)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	meta, _, err := split(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	sk := &Skill{
		Name:           meta["name"],
		Description:    meta["description"],
		Dir:            dir,
		ArgumentHint:   meta["argument-hint"],
		UserInvocable:  !isFalse(meta["user-invocable"]),
		ModelInvocable: !isTrue(meta["disable-model-invocation"]),
	}
	if sk.Name == "" {
		sk.Name = filepath.Base(dir)
	}
	if !validName(sk.Name) {
		return nil, fmt.Errorf("%s: invalid skill name %q (lowercase letters, digits and hyphens, at most %d)", path, sk.Name, MaxNameLen)
	}
	if sk.Description == "" {
		return nil, fmt.Errorf("%s: description is required", path)
	}
	if len(sk.Description) > MaxDescriptionLen {
		sk.Description = sk.Description[:MaxDescriptionLen]
	}
	if t := meta["allowed-tools"]; t != "" {
		for _, f := range strings.FieldsFunc(t, func(r rune) bool { return r == ',' || r == ' ' }) {
			if f = strings.Trim(f, `"'[]`); f != "" {
				sk.AllowedTools = append(sk.AllowedTools, f)
			}
		}
	}
	return sk, nil
}

// Body returns the skill's instructions: SKILL.md without its frontmatter.
func (s Skill) Body() (string, error) {
	if s.Plugin != "" {
		return s.pluginBody()
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, FileName))
	if err != nil {
		return "", err
	}
	_, body, err := split(string(data))
	if err != nil {
		return "", err
	}
	if len(body) > MaxBodyBytes {
		body = body[:MaxBodyBytes] + "\n… (truncated)"
	}
	return strings.TrimSpace(body), nil
}

// Files lists the skill's supporting files (relative paths, SKILL.md
// excluded), so the model knows what it can load next.
func (s Skill) Files() []string {
	if s.File != "" {
		return nil // a plugin's command is one file; its neighbours are other commands
	}
	var out []string
	_ = filepath.WalkDir(s.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= maxFiles {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && p != s.Dir {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(s.Dir, p)
		if rel != FileName {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

// ReadFile reads a supporting file, confined to the skill directory.
func (s Skill) ReadFile(rel string) (string, error) {
	if s.File != "" {
		return "", fmt.Errorf("%q has no supporting files", s.Name)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q is outside the skill directory", rel)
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
		return "", fmt.Errorf("%q is outside the skill directory", rel)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	if len(data) > MaxBodyBytes {
		return string(data[:MaxBodyBytes]) + "\n… (truncated)", nil
	}
	return string(data), nil
}

// Expand renders the body for a user invocation (/<name> args): $ARGUMENTS
// is replaced by args, $0, $1 … by the whitespace-split arguments, and when
// the body has no placeholder the arguments are appended, as Claude Code
// does.
func Expand(body, args string) string {
	args = strings.TrimSpace(args)
	if !strings.Contains(body, "$ARGUMENTS") && !argIndexRE.MatchString(body) {
		if args == "" {
			return body
		}
		return body + "\n\nARGUMENTS: " + args
	}
	fields := strings.Fields(args)
	out := strings.ReplaceAll(body, "$ARGUMENTS", args)
	return argIndexRE.ReplaceAllStringFunc(out, func(m string) string {
		var i int
		_, _ = fmt.Sscanf(m[1:], "%d", &i)
		if i < len(fields) {
			return fields[i]
		}
		return ""
	})
}

var argIndexRE = regexp.MustCompile(`\$[0-9]+\b`)

var nameRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func validName(n string) bool { return len(n) <= MaxNameLen && nameRE.MatchString(n) }

func isTrue(v string) bool  { return strings.EqualFold(strings.TrimSpace(v), "true") }
func isFalse(v string) bool { return strings.EqualFold(strings.TrimSpace(v), "false") }

// split separates YAML frontmatter from the body. It understands the subset
// SKILL.md files use: "key: value" lines, quoted values, folded (>) and
// literal (|) block scalars, and "- item" lists (joined with ", ").
func split(doc string) (map[string]string, string, error) {
	doc = strings.TrimPrefix(doc, "\ufeff")
	doc = strings.ReplaceAll(doc, "\r\n", "\n")
	if !strings.HasPrefix(doc, "---\n") {
		return nil, "", errors.New("missing YAML frontmatter (the file must start with ---)")
	}
	rest := doc[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return nil, "", errors.New("unterminated YAML frontmatter")
	}
	front, body := rest[:end], rest[end+4:]
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[i+1:]
	} else {
		body = ""
	}
	meta := map[string]string{}
	var key, block string // block is ">" or "|" while reading a block scalar
	var lines []string
	flush := func() {
		if key == "" {
			return
		}
		switch block {
		case "|":
			meta[key] = strings.Join(lines, "\n")
		case ">", "-":
			sep := " "
			if block == "-" {
				sep = ", "
			}
			meta[key] = strings.Join(lines, sep)
		}
		key, block, lines = "", "", nil
	}
	sc := bufio.NewScanner(strings.NewReader(front))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if block != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || trimmed == "") {
			if block == "-" {
				if v, ok := strings.CutPrefix(trimmed, "- "); ok {
					lines = append(lines, unquote(v))
				}
				continue
			}
			lines = append(lines, trimmed)
			continue
		}
		flush()
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(line, " ") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case v == "|" || v == "|-" || v == "|+":
			key, block = k, "|"
		case v == ">" || v == ">-" || v == ">+":
			key, block = k, ">"
		case v == "":
			key, block = k, "-" // a list may follow
		default:
			meta[k] = unquote(v)
		}
	}
	flush()
	return meta, body, sc.Err()
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
		inner := v[1 : len(v)-1]
		if v[0] == '"' {
			inner = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n").Replace(inner)
		} else {
			inner = strings.ReplaceAll(inner, "''", "'")
		}
		return inner
	}
	return v
}

// Find returns the skill named name.
func Find(all []Skill, name string) (Skill, bool) {
	for _, s := range all {
		if s.Name == name {
			return s, true
		}
	}
	return Skill{}, false
}
