package config

import (
	"os"
	"path/filepath"
	"strings"
)

// Permission rule scopes: where a rule is saved (Claude Code's names).
const (
	ScopeLocal   = "local"   // <project>/.onlybash/settings.local.json
	ScopeProject = "project" // <project>/.onlybash/settings.json (committed)
	ScopeUser    = "user"    // ~/.onlybash/settings.json
	ScopeFlag    = "flag"    // --settings, for one conversation
	ScopeManaged = "managed" // the administrator's file; read-only here
)

// PermissionRule is one allow, ask or deny rule and the file it is in.
type PermissionRule struct {
	_     [0]func()
	List  string // allow, ask or deny
	Rule  string
	Scope string
	Path  string
}

// PermissionRules lists the rules that apply to a task in projectDir, in
// the order ReadTaskPermissions merges them, each with its file, so /permissions
// can show and delete them. A committed project file's allow rules do not
// apply (see taskPermissions) and are not listed.
func PermissionRules(projectDir string, sources []string, flag ...*Settings) []PermissionRule {
	use := func(s string) bool {
		if len(sources) == 0 {
			return true
		}
		for _, x := range sources {
			if x == s {
				return true
			}
		}
		return false
	}
	var out []PermissionRule
	seen := map[string]bool{}
	add := func(scope, path string, lists ...string) {
		s, err := readLayerOr(path, flag, readKnownLayer)
		if err != nil || s == nil || s.Permissions == nil {
			return
		}
		p := s.Permissions
		for _, l := range lists {
			var rules []string
			switch l {
			case "allow":
				rules = p.Allow
				if scope == ScopeLocal {
					rules = withoutUnsandboxed(rules)
				}
			case "ask":
				rules = p.Ask
			case "deny":
				rules = p.Deny
			}
			for _, r := range rules {
				if key := l + "\x00" + r; !seen[key] {
					seen[key] = true
					out = append(out, PermissionRule{List: l, Rule: r, Scope: scope, Path: path})
				}
			}
		}
	}
	if m, err := readKnown(ManagedSettingsPath()); err != nil || m.AllowManagedPermissionRulesOnly {
		add(ScopeManaged, ManagedSettingsPath(), "allow", "ask", "deny")
		return out
	}
	if use(SourceUser) {
		add(ScopeUser, SettingsPath(), "allow", "ask", "deny")
	}
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		if use(SourceProject) && !samePath(shared, SettingsPath()) {
			add(ScopeProject, shared, "ask", "deny")
		}
		if use(SourceLocal) {
			add(ScopeLocal, local, "allow", "ask", "deny")
		}
	}
	if flagLayer(flag) != nil {
		add(ScopeFlag, FlagPath, "allow", "ask", "deny")
	}
	add(ScopeManaged, ManagedSettingsPath(), "allow", "ask", "deny")
	return out
}

// withoutUnsandboxed drops the BashUnsandboxed allow rules of a file in the
// project folder. Like "sandbox" itself they count only in the user's and
// the managed settings, which no command the agent runs can write.
func withoutUnsandboxed(rules []string) []string {
	var out []string
	for _, r := range rules {
		if name, _, _ := strings.Cut(r, "("); strings.TrimSpace(name) != "BashUnsandboxed" {
			out = append(out, r)
		}
	}
	return out
}

// PermissionScopePath is the settings file a rule of scope is saved in.
func PermissionScopePath(projectDir, scope string) string {
	shared, local := projectSettingsPaths(projectDir)
	switch scope {
	case ScopeLocal:
		return local
	case ScopeProject:
		return shared
	case ScopeUser:
		return SettingsPath()
	}
	return ""
}

// PermissionScopeLabel names a scope's file for the user.
func PermissionScopeLabel(scope string) string {
	switch scope {
	case ScopeLocal:
		return filepath.Join(ProjectDir, LocalSettingsFile)
	case ScopeProject:
		return filepath.Join(ProjectDir, SettingsFile)
	case ScopeFlag:
		return FlagPath
	case ScopeUser:
		p := SettingsPath()
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
				return "~/" + rest
			}
		}
		return p
	}
	return "managed settings"
}
