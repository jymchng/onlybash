package config

import (
	"encoding/json"
	"slices"

	"github.com/jymchng/onlybash/internal/mcp"
)

// What the managed setting strictPluginOnlyCustomization can lock: then only
// what the administrator and plugins bring counts, and what OnlyBash has.
const (
	LockSkills = "skills" // and commands
	LockAgents = "agents"
	LockHooks  = "hooks"
	LockMCP    = "mcp"
)

var locks = []string{LockSkills, LockAgents, LockHooks, LockMCP}

// locked reads the setting. true, and what is neither a list nor false, locks
// everything; names in a list that OnlyBash does not know are unknown.
func locked(v json.RawMessage) (on, unknown []string) {
	if len(v) == 0 || string(v) == "null" || string(v) == "false" {
		return nil, nil
	}
	var list []json.RawMessage
	if json.Unmarshal(v, &list) != nil {
		return locks, nil
	}
	for _, e := range list {
		var name string
		if json.Unmarshal(e, &name) == nil && slices.Contains(locks, name) {
			on = append(on, name)
		} else {
			unknown = append(unknown, string(e))
		}
	}
	return on, unknown
}

// PluginOnly reports whether the administrator locked what (LockSkills …). A
// managed file that cannot be read may have done so.
func PluginOnly(what string) bool {
	s, err := readKnown(ManagedSettingsPath())
	if err != nil {
		return true
	}
	on, _ := locked(s.StrictPluginOnlyCustomization)
	return slices.Contains(on, what)
}

// blockOwnMCP marks the servers of the person's and the project's files when
// those are locked. One of --mcp-config stays, as in Claude Code.
func blockOwnMCP(entries []mcp.Entry) {
	own := func(e *mcp.Entry) bool {
		return !e.Managed && e.Blocked == "" && e.Scope != mcp.ScopePlugin && e.Scope != mcp.ScopeDynamic
	}
	if !slices.ContainsFunc(entries, func(e mcp.Entry) bool { return own(&e) }) || !PluginOnly(LockMCP) {
		return
	}
	for i := range entries {
		if own(&entries[i]) {
			entries[i].Blocked = "blocked by strictPluginOnlyCustomization in " + ManagedSettingsPath()
		}
	}
}
