package runtime

// "Don't ask again": what the answer covers for the session, and the rule
// it saves for the project (PRD-074).

import (
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// RuleStore keeps the allow rules a person saves from the permission prompt.
type RuleStore interface {
	// File is the settings file a rule goes to, or "" when one saved there
	// would not count (git tracks it, for example).
	File() string
	Save(rule string) error
}

const (
	alwaysInProject = "Yes, and don't ask again in this project"
	// maxSavedRule keeps a rule short enough to be read in the prompt.
	maxSavedRule = 200
	// maxPrefixes is how many kinds of command one answer may cover.
	maxPrefixes = 5
)

// add makes an allow rule count for the rest of the run.
func (r *PermissionRules) add(rule string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.saved = append(r.saved, rule)
}

func (r *PermissionRules) allows() []string {
	return append(r.ownAllows(), r.byHooks.list("allow")...)
}

// ownAllows are allows without those that a hook made.
func (r *PermissionRules) ownAllows() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append(slices.Clone(r.Allow), r.saved...)
}

// projectRule is the rule offered for this call, or "" when none can be
// saved. decided is what the rules and hooks say about the call with it.
func projectRule(cfg *Config, class permClass, tool, detail string, decided func(ruleDecision) ruleDecision) string {
	if cfg.RuleStore == nil || cfg.Rules == nil || touchesApprovals(detail, cfg.Workspace) {
		return ""
	}
	rule := ""
	switch class {
	case permExec:
		if commandSensitive(cfg, detail, networkAllowed(cfg), cfg.Workspace) {
			return ""
		}
		rule = commandRule(detail, cfg.Workspace)
		if effectiveMode(cfg) == core.PermPlan && broadRule(rule) {
			rule = "Bash(" + strings.TrimSpace(detail) + ")" // a wider one does not count here
		}
		if w := blockedWrites(cfg, detail); w != nil && rule != "" {
			if w.unknown || w.protected {
				return ""
			}
			rule = "Bash(" + strings.TrimSpace(detail) + ")" // the file is part of it
		}
	case permWeb:
		if tool == "web_search" {
			rule = "WebSearch"
		} else if u, err := url.Parse(detail); err == nil && plainHost.MatchString(u.Hostname()) {
			rule = "WebFetch(domain:" + strings.ToLower(u.Hostname()) + ")"
		}
	case permExternal:
		same := func(x ExternalTool) bool { return x.Schema.Name == tool && x.Ambiguous }
		if strings.HasPrefix(tool, "mcp__") && strings.Count(tool, "__") > 1 && !strings.Contains(tool, "*") && !slices.ContainsFunc(cfg.ExternalTools, same) {
			rule = tool
		}
	}
	if rule == "" || len([]rune(rule)) > maxSavedRule || visibleCommand(rule) != rule {
		return ""
	}
	with := &PermissionRules{Allow: []string{rule}, Ask: cfg.Rules.askRules(), Deny: cfg.Rules.denies()}
	if d, _ := with.decide(tool, detail, cfg.Workspace); decided(d) != ruleAllow {
		return ""
	}
	return rule
}

var (
	plainHost  = lazyregexp.New(`^[0-9A-Za-z.:-]+$`)
	subcommand = lazyregexp.New(`^[0-9A-Za-z][0-9A-Za-z:._-]*$`)
)

// commandRule is the Bash rule for a command line: every use of a
// subcommand ("go test"), or the line exactly as it is.
func commandRule(cmd, root string) string {
	cmd = strings.TrimSpace(cmd)
	parts, ok := splitQuoted(cmd)
	if !ok || len(parts) == 0 || strings.ContainsAny(cmd, "*\n\r\t") {
		return ""
	}
	var need []commandPart
	for _, p := range parts {
		if p.subst {
			return "" // the same text can run something else tomorrow
		}
		if !readOnlyCommand(p.text, root) {
			need = append(need, p)
		}
	}
	last := parts[len(parts)-1].text
	switch {
	case len(need) == 1:
		if p := widePrefix(need[0].text); p != "" {
			return "Bash(" + p + ":*)"
		}
	case len(need) == 2 && len(parts) == 2 && strings.HasPrefix(need[0].text, "cd "):
		if head, ok := strings.CutSuffix(cmd, last); ok && widePrefix(last) != "" {
			return "Bash(" + head + widePrefix(last) + ":*)" // cd web && go test:*
		}
	}
	return "Bash(" + cmd + ")"
}

// widePrefix is the program and subcommand a rule may cover with any
// arguments, or "". A program named by its path, or behind a variable that
// may change what runs, is not one: a rule for it is for the exact line.
func widePrefix(cmd string) string {
	if _, exact := sessionPrefix(cmd); exact {
		return ""
	}
	p := commandPrefix(cmd)
	program, sub, ok := strings.Cut(p, " ")
	if !ok || strings.ContainsAny(program, "=/") || runsAnything()[program][sub] || !subcommand.MatchString(sub) || cmd != p && !strings.HasPrefix(cmd, p+" ") {
		return ""
	}
	return p
}

//go:noinline
func set(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

// runsAnything are the subcommands whose arguments name code to run or to
// install, so that a rule with any arguments would allow nearly everything.
var runsAnything = sync.OnceValue(func() map[string]map[string]bool {
	return map[string]map[string]bool{
		"git":     set("config rebase bisect submodule filter-branch difftool mergetool clone"),
		"go":      set("run tool generate install get"),
		"npm":     set("exec x create init install i add update up config set"),
		"pnpm":    set("exec dlx create init install i add update up config"),
		"yarn":    set("exec dlx node create init install add up upgrade config global"),
		"bun":     set("run x create init install i add update"),
		"cargo":   set("install add"),
		"docker":  set("run exec compose container buildx"),
		"kubectl": set("run exec debug apply create plugin"),
		"pip":     set("install download wheel config"),
		"uv":      set("run tool pip add sync python"),
	}
})

// grammarWords start a part of a line without being its command.
var grammarWords = set("if then elif else fi while until for do done case esac select in function coproc time ! { } [[")

// sessionPrefixes are the kinds of command "don't ask again this session"
// covers for a line: one for each part that needs an answer. The prompt
// shows them all; nil when it cannot. exact is set when the answer has to be
// for the line itself.
func sessionPrefixes(cmd, root string) (out []string, exact bool) {
	parts, ok := splitQuoted(cmd)
	first := func() ([]string, bool) {
		p, exact := sessionPrefix(firstSegment(cmd))
		if p == "" {
			return nil, exact
		}
		return []string{p}, false
	}
	if !ok {
		return first()
	}
	changed := changesLookup(parts) // as commandAllowedBySession
	for i, p := range parts {
		if !changed && readOnlyCommand(p.text, root) || i == 0 && entersProject(cmd, parts, root) {
			continue
		}
		c, only := sessionPrefix(p.text)
		if only {
			exact = true
			continue
		}
		if c == "" {
			return nil, false
		}
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	if exact {
		return nil, true
	}
	if len(out) == 0 {
		return first()
	}
	if len(out) > maxPrefixes {
		return nil, false
	}
	return out, false
}

// entersProject reports whether a line starts with a cd to a folder of the
// project, which needs no answer of its own. As in Claude Code it does with
// git, which runs what the folder's repository configures, and with a
// program that is found from the folder, such as ./npm.
func entersProject(cmd string, parts []commandPart, root string) bool {
	if root == "" || len(parts) < 2 || touchesApprovals(cmd, root) {
		return false
	}
	for _, p := range parts[1:] {
		if f := programWords(p.text, root); len(f) == 0 || f[0] == "git" || f[0] == "cd" {
			return false
		}
	}
	dir, ok := strings.CutPrefix(parts[0].text, "cd ")
	dir = strings.TrimSpace(dir)
	if !ok || !plainFolder.MatchString(dir) {
		return false
	}
	if !filepath.IsAbs(dir) {
		if dir[0] == '/' { // a root of the shell's own, on Windows
			return false
		}
		dir = filepath.Join(root, dir)
	}
	// A link in the project can lead out of it.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return false
	}
	return within(root, real)
}

var plainFolder = lazyregexp.New(`^[0-9A-Za-z_./][0-9A-Za-z_./-]*$`)

// joinWords lists prefixes for the prompt: `a`, `b` and `c`.
func joinWords(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = "`" + w + "`"
	}
	if len(q) < 2 {
		return strings.Join(q, "")
	}
	return strings.Join(q[:len(q)-1], ", ") + " and " + q[len(q)-1]
}

// offerRule adds the choice that saves rule, before "No", which stays last.
func offerRule(cfg *Config, q *core.Question, rule, file string) {
	if rel, err := filepath.Rel(cfg.Workspace, file); err == nil && filepath.IsLocal(rel) {
		file = filepath.ToSlash(rel)
	}
	q.Options = slices.Insert(q.Options, len(q.Options)-1, core.QuestionOption{
		Label: alwaysInProject, Description: "saves " + rule + " in " + file,
	})
}

// saveRule keeps a rule the person chose. The command runs either way: they
// said yes to it.
func (e *EngineImpl) saveRule(cfg *Config, rule, file string) {
	data := map[string]any{"rule": rule, "file": file}
	if err := cfg.RuleStore.Save(rule); err != nil {
		data["error"] = err.Error()
	} else {
		cfg.Rules.add(rule)
	}
	e.emit(cfg, "permission.saved", data)
}
