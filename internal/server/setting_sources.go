package server

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/skills"
)

// sourcesKey is the task metadata of --setting-sources: some of user, project
// and local, with commas; "" is all of them.
const sourcesKey = "setting_sources"

// sourceCounts reports whether what is found in the scope user or project
// counts with these sources.
func sourceCounts(sources, scope string) bool {
	return sources == "" || slices.ContainsFunc(strings.Split(sources, ","), func(s string) bool { return strings.TrimSpace(s) == scope })
}

// listFor is the metadata of a task with what a client's list is asked for.
func listFor(more api.Folders) map[string]string {
	return map[string]string{addDirsKey: strings.Join(more.Added, "\n"), sourcesKey: more.Sources}
}

// skillRoots are the folders with the skills and commands of a run in dir.
// The administrator's count always.
func skillRoots(dir, sources string) []skills.Root {
	return slices.DeleteFunc(config.SkillRoots(dir), func(r skills.Root) bool {
		return r.Scope != skills.ScopeManaged && !sourceCounts(sources, string(r.Scope))
	})
}
