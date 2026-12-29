package config

import (
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/skills"
)

// Skills, commands and agents of the administrator (card #466) are in the
// folder of the managed settings, /etc/onlybash/.claude/skills and so on. They
// go before all others and need no approval, so each file and the folders it
// is in must belong to the administrator.

// SkillRoots are the folders with the skills and commands for a session in
// dir: the administrator's, the person's, the project's, unless those of the
// last two are locked.
func SkillRoots(dir string) []skills.Root {
	if PluginOnly(LockSkills) {
		return skills.ManagedRoots(managedFolder(), byAdmin)
	}
	home, _ := os.UserHomeDir()
	return append(skills.ManagedRoots(managedFolder(), byAdmin), skills.Roots(Home(), home, ProjectFolders(dir)...)...)
}

// AgentRoots are those with the agent files.
func AgentRoots(dir string) []agentdefs.Root {
	if PluginOnly(LockAgents) {
		return agentdefs.ManagedRoots(managedFolder(), byAdmin)
	}
	home, _ := os.UserHomeDir()
	return append(agentdefs.ManagedRoots(managedFolder(), byAdmin), agentdefs.Roots(Home(), home, ProjectFolders(dir)...)...)
}

func managedFolder() string { return filepath.Dir(ManagedSettingsPath()) }

// ownedByAdmin reports whether a file or folder belongs to the administrator
// and nobody else can write to it. Tests replace it.
var ownedByAdmin = adminOwns

// byAdmin says why a file below the managed folder does not count: it, or a
// folder on the way to it, is not the administrator's, or it is a link out.
func byAdmin(file string) error {
	top, err := filepath.EvalSymlinks(managedFolder())
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(file)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(top, real); err != nil || !filepath.IsLocal(rel) {
		return errs.Errorf("not used: it is a link out of the administrator's folder %s", top)
	}
	for p := real; ; p = filepath.Dir(p) {
		if !ownedByAdmin(p) {
			return errs.Errorf("not used: %s does not belong to the administrator, or others can write to it", p)
		}
		if p == top || p == filepath.Dir(p) {
			return nil
		}
	}
}
