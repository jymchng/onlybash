package runtime

// Claude Code's permission rules (settings "permissions": allow, ask,
// deny). A rule is a tool name, optionally with a specifier:
//
//	Bash                        every command
//	Bash(npm run test)          exactly that command
//	Bash(npm run *)             a glob: * matches anything, spaces included
//	Bash(npm run test:*)        Claude Code's older prefix form
//	Read(./.env)  Edit(src/**)  paths, gitignore-style: ./x and x are
//	                            relative to the project, /x too (Claude Code
//	                            reads /x from the project root), //x is
//	                            absolute, ~/x is in the home directory
//	Read(!x)                    leaves x out of the rules before it, in deny
//	                            and ask (config.CarveOut)
//	Write(…)                    as Edit, for new files only
//	BashUnsandboxed(git push *) a command outside the sandbox (PRD-061); an
//	                            allow rule covers one simple command only
//	WebFetch(domain:example.com)
//	WebSearch
//	mcp__server  mcp__server__tool  (mcp__server__* also works)
//
// Deny and ask rules take a glob for the tool's name (*, Web*, mcp__*), see
// the commands inside a line, and their Read and Edit paths also apply to the
// files a bash command names (command_read.go). Allow rules do none of this.
//
// Deny wins over ask, ask over allow. Deny refuses in every mode, bypass
// included; ask prompts in every mode that can ask, bypass included; allow
// lets the action run without a prompt (plan mode stays read-only).

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/skills"
)

// PermissionRules are the merged allow/ask/deny lists.
type PermissionRules struct {
	Allow, Ask, Deny []string
	// Source says where a deny rule comes from, after "in": a file, or
	// "the agent file …". A rule without one is "in the settings".
	Source map[string]string
	// Project are the deny rules that only a file of the project has.
	Project map[string]bool

	mu    sync.RWMutex // tool calls run at once
	saved []string     // allow rules the person saved during the run
	// denied are the disallowed-tools of the skills this turn uses, deniedBy
	// names the last of them.
	denied   []string
	deniedBy string
	granted  *skillGrant   // skill_allows.go
	byHooks  *sessionRules // hook_updates.go
}

// source is where a deny rule comes from, for a refusal.
func (r *PermissionRules) source(rule string) string {
	if s := r.Source[rule]; s != "" {
		return s
	}
	if slices.Contains(r.skillDenies(), rule) && !slices.Contains(r.Deny, rule) {
		return r.deniedBy
	}
	if slices.Contains(r.byHooks.list("deny"), rule) || slices.Contains(r.byHooks.list("ask"), rule) {
		return "the rules that a hook made for this conversation"
	}
	return "the settings"
}

// useSkill refuses what the skill's disallowed-tools names for the rest of the
// turn.
func (cfg *Config) useSkill(sk skills.Skill) {
	if len(sk.DisallowedTools) == 0 {
		return
	}
	if cfg.Rules == nil {
		cfg.Rules = &PermissionRules{}
	}
	r := cfg.Rules
	r.mu.Lock()
	defer r.mu.Unlock()
	r.denied = append(r.denied, sk.DisallowedTools...)
	r.deniedBy = "the skill " + sk.Name
}

// skillDenies are the rules of useSkill.
func (r *PermissionRules) skillDenies() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.denied
}

// denies are the deny rules in force now.
func (r *PermissionRules) denies() []string {
	if own := append(slices.Clone(r.skillDenies()), r.byHooks.list("deny")...); len(own) > 0 {
		return append(slices.Clone(r.Deny), own...)
	}
	return r.Deny
}

// refusesCall refuses a call of a tool that a skill took away: the model still
// has it on its list.
func (r *PermissionRules) refusesCall(tool string) *toolResult {
	rule := removedBy(r.skillDenies(), tool)
	if rule == "" {
		return nil
	}
	res := errorResult("The rule %q in %s refuses %s. Go on without it.", rule, r.source(rule), tool)
	return &res
}

// deniesUnsandboxed reports whether a deny rule refuses every command
// outside the sandbox.
func (r *PermissionRules) deniesUnsandboxed() bool {
	if r == nil {
		return false
	}
	for _, rule := range r.denies() {
		name, spec, _ := strings.Cut(strings.TrimSpace(rule), "(")
		if spec = strings.TrimSuffix(spec, ")"); refusalCovers(strings.TrimSpace(name), unsandboxedAction) && (spec == "" || spec == "*") {
			return true
		}
	}
	return false
}

// ruleDecision is what the rules say about one action.
type ruleDecision int

const (
	ruleNone ruleDecision = iota
	ruleAllow
	ruleAsk
	ruleDeny
)

// decide applies the rules to a tool call. tool is OnlyBash's tool name;
// detail is the command, path, URL or arguments; root is the project.
func (r *PermissionRules) decide(tool, detail, root string) (ruleDecision, string) {
	if r == nil {
		return ruleNone, ""
	}
	details, denies := []string{detail}, r.denies()
	var line *commandLine
	switch tool {
	case "read", viewImageName, "write", "edit":
		if !filepath.IsAbs(detail) {
			detail = filepath.Join(root, detail)
		}
		details = withTarget(root, detail)
	case "bash", unsandboxedAction:
		if len(denies)+len(r.askRules()) > 0 {
			line = &commandLine{line: detail, root: root}
		}
	}
	for _, list := range []struct {
		rules []string
		d     ruleDecision
	}{{denies, ruleDeny}, {r.askRules(), ruleAsk}, {r.allowsNow(detail), ruleAllow}} {
		for _, rule := range list.rules {
			matched := func(detail string) bool { return ruleMatches(rule, tool, detail, root, list.d) }
			if list.d == ruleAllow {
				// A link into a place that is not allowed is not allowed: what
				// counts is the real path, the last one.
				if matched(details[len(details)-1]) {
					return list.d, rule
				}
			} else if slices.ContainsFunc(details, matched) || line != nil && line.matches(rule, tool) {
				return list.d, config.RuleText(rule)
			}
		}
	}
	return ruleNone, ""
}

// removes returns the deny rule that takes a whole tool off the model's
// list, or "": the tool's name, a glob for it, or Name(*). A glob leaves the
// tools that end a run.
func (r *PermissionRules) removes(tool string) string {
	if r == nil {
		return ""
	}
	return removedBy(r.denies(), tool)
}

func removedBy(rules []string, tool string) string {
	if tool == "finish" {
		return ""
	}
	for _, rule := range rules {
		name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rule), "(*)"))
		if strings.Contains(name, "(") || strings.Contains(name, "*") && tool == structuredToolName {
			continue
		}
		if refusalCovers(name, tool) {
			return rule
		}
	}
	return ""
}

// commandLine is a shell line as deny and ask rules see it beyond
// ruleMatches: the commands inside others, and the files they name. It is
// read when the first rule needs it.
type commandLine struct {
	line, root string
	read       bool
	cmds       []simpleCommand
	filesRead  bool
	files      []fileUse
}

func (c *commandLine) commands() []simpleCommand {
	if !c.read {
		c.read, c.cmds = true, commandsInside(c.line)
	}
	return c.cmds
}

func (c *commandLine) matches(rule, tool string) bool {
	name, spec, _ := strings.Cut(strings.TrimSpace(rule), "(")
	name, spec = strings.TrimSpace(name), strings.TrimSuffix(spec, ")")
	if spec == "" || spec == "*" {
		return false // the tool as a whole
	}
	reads, writes := strings.EqualFold(name, "Read"), strings.EqualFold(name, "Edit") || strings.EqualFold(name, "Write")
	if !reads && !writes {
		if !refusalCovers(name, tool) {
			return false
		}
		return slices.ContainsFunc(c.commands(), func(cmd simpleCommand) bool {
			prefix, bare := strings.CutSuffix(spec, " *") // "rm *" is also rm alone
			names := func(text string) bool {
				return text != "" && (commandMatches(spec, text) || bare && text == prefix)
			}
			// \rm and "rm" are rm.
			return names(cmd.text) || len(cmd.words) > 0 && cmd.words[0].quoted && names(joinWordTexts(cmd.words))
		})
	}
	if !c.filesRead {
		c.filesRead, c.files = true, filesOf(c.commands(), c.root)
	}
	// A rule for what is in a folder is also about the folder: grep -r x dir.
	folder := spec
	if _, not := config.CarvedOut(spec); len(not) == 0 {
		folder = strings.TrimSuffix(spec, "/**")
	}
	for _, f := range c.files {
		if (reads && f.read || writes && f.write) && slices.ContainsFunc(f.paths, func(p string) bool {
			return pathMatches(spec, p, c.root, ruleDeny) || folder != spec && pathMatches(folder, p, c.root, ruleDeny)
		}) {
			return true
		}
	}
	return false
}

// ruleMatches reports whether rule covers the call. For a compound
// command, deny and ask match when any part matches; allow only when every
// part is matched or read-only.
func ruleMatches(rule, tool, detail, root string, d ruleDecision) bool {
	name, spec, hasSpec := strings.Cut(strings.TrimSpace(rule), "(")
	if hasSpec {
		spec = strings.TrimSuffix(spec, ")")
	}
	name = strings.TrimSpace(name)
	switch {
	case d != ruleAllow:
		if !refusalCovers(name, tool) {
			return false
		}
		if strings.HasPrefix(name, "mcp__") {
			// A rule for a server or a glob has no parameter: every call.
			return !hasSpec || !strings.EqualFold(name, tool) || paramMatches(spec, detail)
		}
	case strings.HasPrefix(name, "mcp__"):
		return !hasSpec && mcpAllowMatches(name, tool)
	case !ruleCovers(name, tool):
		return false
	}
	if tool == unsandboxedAction && d == ruleAllow && !singleCommand(detail) {
		return false
	}
	if !hasSpec || spec == "" || spec == "*" {
		return true
	}
	switch tool {
	case "bash", unsandboxedAction:
		if d == ruleAllow && tool == unsandboxedAction {
			return commandMatches(spec, detail)
		}
		if d == ruleAllow {
			return allowRuleCovers(spec, detail, root)
		}
		segs := commandSegments(detail)
		if len(segs) == 0 {
			return false
		}
		if commandMatches(spec, detail) {
			return true
		}
		for _, s := range segs {
			if commandMatches(spec, s) {
				return true
			}
		}
		return false
	case "web_fetch":
		if host, ok := strings.CutPrefix(spec, "domain:"); ok {
			u, err := url.Parse(detail)
			if err != nil {
				return false
			}
			h := strings.ToLower(u.Hostname())
			host = strings.ToLower(host)
			if d != ruleAllow {
				h, host = strings.TrimSuffix(h, "."), strings.TrimSuffix(host, ".")
				if host == "*" || strings.Contains(strings.TrimPrefix(host, "*."), "*") {
					return hostGlob(host, h)
				}
			}
			if after, ok := strings.CutPrefix(host, "*."); ok {
				return h == after || strings.HasSuffix(h, "."+after)
			}
			return h == host
		}
		return globMatch(spec, detail)
	case "web_search":
		return globMatch(spec, detail)
	case "read", viewImageName, "write", "edit":
		return pathMatches(spec, detail, root, d)
	}
	return globMatch(spec, detail)
}

// hostGlob is * as "anything between two dots", and at the start, alone or
// before a dot, as anything.
func hostGlob(pattern, host string) bool {
	if pattern == "*" {
		return true
	}
	first := ""
	if rest, ok := strings.CutPrefix(pattern, "*."); ok {
		first, pattern = `(?:.*\.)?`, rest
	}
	ok, _ := regexp.MatchString("^"+first+strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, "[^.]*")+"$", host)
	return ok
}

// refusalCovers reports whether the name in a deny or ask rule covers a
// tool. It may be a glob for the whole name, and Claude Code's name for the
// tool as well as OnlyBash's; case does not matter.
func refusalCovers(name, tool string) bool {
	if name == tool || ruleCovers(name, tool) {
		return true
	}
	if server, ok := strings.CutPrefix(name, "mcp__"); ok && server != "" && !strings.Contains(name, "*") {
		return strings.HasPrefix(tool, name+"__") // all of that server's tools
	}
	names := append([]string{tool}, hooks.ToolNames(tool)...)
	if tool == unsandboxedAction {
		names = []string{ruleUnsandboxed}
	}
	name = strings.ToLower(name)
	return slices.ContainsFunc(names, func(n string) bool { return globMatch(name, strings.ToLower(n)) })
}

// ruleCovers maps Claude Code's tool names onto OnlyBash's.
func ruleCovers(name, tool string) bool {
	if tool == unsandboxedAction || name == ruleUnsandboxed {
		return tool == unsandboxedAction && name == ruleUnsandboxed
	}
	switch name {
	case "Bash":
		return tool == "bash"
	case "Edit":
		return tool == "edit" || tool == "write" // Edit covers every file change
	case "Write":
		return tool == "write"
	case "WebFetch":
		return tool == "web_fetch"
	case "WebSearch":
		return tool == "web_search"
	case "TodoWrite":
		return tool == "todo_write"
	}
	if strings.EqualFold(name, "read") {
		return tool == "read" || tool == viewImageName
	}
	return strings.EqualFold(name, tool)
}

// mcpAllowMatches is mcpRuleMatches for an allow rule: a glob must name its
// server, so that no other server's tools are approved with it.
func mcpAllowMatches(rule, tool string) bool {
	if head, _, glob := strings.Cut(rule, "*"); glob && strings.Count(head, "__") < 2 {
		return false
	}
	return mcpRuleMatches(rule, tool)
}

func mcpRuleMatches(rule, tool string) bool {
	if rule == tool {
		return true
	}
	if base, ok := strings.CutSuffix(rule, "*"); ok {
		return strings.HasPrefix(tool, base)
	}
	// mcp__server covers all of that server's tools.
	return strings.Count(rule, "__") == 1 && strings.HasPrefix(tool, rule+"__")
}

// commandMatches matches a Bash specifier against one command.
func commandMatches(spec, cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	if prefix, ok := strings.CutSuffix(spec, ":*"); ok {
		return cmd == prefix || strings.HasPrefix(cmd, prefix+" ")
	}
	return globMatch(spec, cmd)
}

// globMatch is * as "anything", newlines included.
func globMatch(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	last := len(parts) - 1
	if last == 0 {
		return s == pattern
	}
	s, ok := strings.CutPrefix(s, parts[0])
	if !ok {
		return false
	}
	for _, p := range parts[1:last] {
		if _, s, ok = strings.Cut(s, p); !ok {
			return false
		}
	}
	return strings.HasSuffix(s, parts[last])
}

// pathMatches matches a gitignore-style path specifier. Folders have more than
// one spelling: behind links (/var is /private/var on macOS) and, on Windows,
// by short names. So the rule's folder counts by its real path too. For an
// allow rule that is the home folder, the project or the first folder of an
// absolute path: a link further down may be the agent's. Deny and ask rules
// follow all of them.
func pathMatches(spec, p, root string, d ruleDecision) bool {
	if strings.HasPrefix(spec, "!") {
		return false
	}
	if spec, not := config.CarvedOut(spec); len(not) > 0 {
		return pathMatches(spec, p, root, d) && !carvedOut(spec, not, p, root)
	}
	abs := p
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, p)
	}
	abs = filepath.Clean(abs)
	base, spec, anchored := ruleBase(spec, abs, root)
	if base == "" {
		return false
	}
	if !anchored && !strings.HasPrefix(spec, "**/") {
		spec = "**/" + spec // at any depth, as in .gitignore
	}
	// linkTarget spells a real path in the project as decide does.
	if pathUnder(base, spec, abs) || base != root && pathUnder(linkTarget(root, base), spec, abs) {
		return true
	}
	if d == ruleAllow || !anchored {
		return false
	}
	real, rest := ruleRealBase(base, spec, root)
	return pathUnder(real, rest, abs)
}

// carvedOut reports whether one of the patterns not leaves the path p out of a
// rule for spec. Nothing is left out in a folder that the rule covers itself.
func carvedOut(spec string, not []string, p, root string) bool {
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	for dir := filepath.Dir(filepath.Clean(p)); ; dir = filepath.Dir(dir) {
		if rel, err := filepath.Rel(root, dir); err != nil || rel == "." || !filepath.IsLocal(rel) {
			break
		}
		if pathMatches(spec, dir, root, ruleDeny) {
			return false
		}
	}
	return slices.ContainsFunc(not, func(n string) bool {
		_, n, anchored := ruleBase(n, p, root)
		if !anchored && !strings.HasPrefix(n, "**/") {
			n = "**/" + n
		}
		return slices.ContainsFunc([]string{root, linkTarget(root, root)}, func(base string) bool {
			rel, err := filepath.Rel(base, p)
			return err == nil && filepath.IsLocal(rel) && globAll(n, "", filepath.ToSlash(rel)) // the file, not its folder
		})
	})
}

// ruleBase splits a path specifier into the folder its anchor means and the
// pattern below that; "" when there is no home folder. abs, a path it is
// compared with, tells the drive on Windows.
func ruleBase(spec, abs, root string) (base, pattern string, anchored bool) {
	base, anchored = root, true
	switch {
	case strings.HasPrefix(spec, "//"):
		base, spec = "/", spec[2:]
		if goruntime.GOOS == "windows" {
			// //c/Users/x and //C:/Users/x, or any drive without a letter.
			base = filepath.VolumeName(abs) + `\`
			if drive, rest, ok := strings.Cut(spec, "/"); ok && len(strings.TrimSuffix(drive, ":")) == 1 {
				base, spec = drive[:1]+`:\`, rest
			}
		} else if first, rest, ok := strings.Cut(spec, "/"); ok && first != "" && !strings.ContainsAny(first, "*?") {
			base, spec = "/"+first, rest
		}
	case strings.HasPrefix(spec, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", false
		}
		base, spec = home, spec[2:]
	case strings.HasPrefix(spec, "./"):
		spec = spec[2:]
	case strings.HasPrefix(spec, "/"):
		spec = spec[1:]
	default:
		anchored = false
	}
	return base, spec, anchored
}

// ruleRealBase is a specifier's folder and pattern with the part before the
// first wildcard by its real path.
func ruleRealBase(base, spec, root string) (real, rest string) {
	fixed := spec
	if glob := strings.IndexAny(spec, "*?"); glob >= 0 {
		cut := strings.LastIndexByte(spec[:glob], '/') + 1
		fixed, rest = spec[:cut], spec[cut:]
	}
	real = linkTarget(root, filepath.Join(base, filepath.FromSlash(fixed)))
	if rest == "" {
		real, rest = filepath.Dir(real), filepath.Base(real)
	}
	return real, rest
}

func pathUnder(base, spec, abs string) bool {
	rel, err := filepath.Rel(base, abs)
	return err == nil && filepath.IsLocal(rel) && pathGlob(filepath.ToSlash(spec), filepath.ToSlash(rel))
}

// pathGlob: * within a segment, ** across segments, a trailing / or /**
// for a directory's contents.
func pathGlob(pattern, rel string) bool {
	return globAll(strings.TrimSuffix(pattern, "/"), "(?:/.*)?", rel) // a directory covers what is inside it
}

// globAll reports whether pattern and then the expression more are all of rel.
func globAll(pattern, more, rel string) bool {
	var b calls.Builder
	if goruntime.GOOS == "windows" || goruntime.GOOS == "darwin" {
		b.WriteString("(?i)") // .ENV opens .env there
	}
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case c == '*' && i+1 < len(pattern) && pattern[i+1] == '*':
			i++
			if i+1 < len(pattern) && pattern[i+1] == '/' {
				i++
				b.WriteString("(?:.*/)?")
			} else {
				b.WriteString(".*")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString(more + "$")
	ok, _ := regexp.MatchString(b.String(), rel)
	return ok
}
