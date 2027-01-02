package runtime

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/skills"
)

// skillGrant is what the allowed-tools of the skills used in this run allow.
type skillGrant struct {
	dir   string
	rules []string
}

// skillAllows are the rules of a skill's allowed-tools that count here: none of
// a folder that the person has not trusted, the project's or one of --add-dir,
// and none but a bundled skill's when only the administrator's rules count. Where
// the hooks of the person's and the project's files are locked, a skill that was
// written with some does not get its tools without them.
func (cfg *Config) skillAllows(sk *skills.Skill) []string {
	if cfg.skillsGrantNothing() || len(sk.AllowedTools) == 0 || sk.Remote != nil || sk.Scope == skills.ScopeProject && !trustedSkill(cfg, sk) ||
		cfg.ManagedRulesOnly && sk.Scope != skills.ScopeBundled || cfg.HooksLocked && sk.Hooks != nil && (sk.Scope == skills.ScopeUser || sk.Scope == skills.ScopeProject) {
		return nil
	}
	return sk.Rules(cfg.skillVars()...)
}

// skillsGrantNothing reports a turn that a program asked for in a conversation
// that it did not begin: what a skill allows is not its to use there.
func (cfg *Config) skillsGrantNothing() bool { return taskFlag(cfg, core.MetaSkillsGrantNothing) }

// allowSkill lets the agent do what the skill's allowed-tools name without a
// question, until the turn ends. Deny and ask rules go first, and auto mode's
// judge still reads each command (autoRules leaves these rules out).
func (cfg *Config) allowSkill(sk *skills.Skill) {
	if rules := cfg.skillAllows(sk); len(rules) > 0 {
		if cfg.Rules == nil {
			cfg.Rules = &PermissionRules{}
		}
		cfg.Rules.Grant(cfg.Workspace, rules)
	}
}

// Grant makes the allow rules of a skill count for the rest of the run, which
// works in dir.
func (r *PermissionRules) Grant(dir string, rules []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.granted != nil {
		rules = append(slices.Clone(r.granted.rules), rules...)
	}
	r.granted = &skillGrant{dir, rules}
}

// allowsNow are the allow rules for one action: the person's, those of Grant and
// those that a hook made. What the person approved is not a hook's to allow.
func (r *PermissionRules) allowsNow(detail string) []string {
	rules := r.ownAllows()
	if more := r.byHooks.list("allow"); len(more) > 0 && !touchesApprovals(detail, "") {
		rules = append(rules, more...)
	}
	r.mu.RLock()
	g := r.granted
	r.mu.RUnlock()
	if g != nil && skillMayAllow(g.dir, detail) {
		rules = append(rules, g.rules...)
	}
	return rules
}

// skillMayAllow reports whether a skill's rules can allow this at all. What the
// person approved is theirs to change. And, as in Claude Code, git does not run
// on a skill's word where the repository is a folder that only looks like one:
// its config file, which may be anybody's, names programs that git runs.
func skillMayAllow(dir, detail string) bool {
	return !touchesApprovals(detail, dir) &&
		(!strings.Contains(strings.ToLower(detail), "git") && !needsOwnRule(detail) || !looksBare(dir))
}

// looksBare reports whether the closest repository at or above dir has HEAD
// directly beside refs or commondir.
func looksBare(dir string) bool {
	is := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	for {
		switch {
		case is(".git"):
			return false
		case is("HEAD") && (is("refs") || is("commondir")):
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}
