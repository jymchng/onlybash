package config

import (
	"os"

	"github.com/jymchng/onlybash/internal/mcp"
)

// MCPPolicy is what the settings of a run in projectDir say about which MCP
// servers may start. What denies counts from every file. A list of allowed
// servers that came with the repository counts only where the person and the
// administrator have none: it can take away, never add. An unknown key in a
// file is no reason to leave its rules out.
func MCPPolicy(projectDir string, flag ...*Settings) (*mcp.Policy, error) {
	managed, err := readKnownLayer(ManagedSettingsPath())
	if err != nil {
		return nil, err
	}
	out := &mcp.Policy{Lookup: os.LookupEnv}
	var theirs mcp.Policy
	take := func(to *mcp.Policy, path string, list *[]mcp.Rule) {
		if list == nil {
			return
		}
		if to.Listed != "" {
			to.Listed += " and "
		}
		to.Listed += path
		to.Allow = append(to.Allow, *list...)
	}
	add := func(path string, s *Settings) {
		for _, r := range s.DeniedMcpServers {
			r.From = path
			out.Deny = append(out.Deny, r)
		}
		switch {
		case managed.AllowManagedMcpServersOnly && s != managed:
		case s.committed:
			take(&theirs, path, s.AllowedMcpServers)
		default:
			take(out, path, s.AllowedMcpServers)
		}
	}
	add(ManagedSettingsPath(), managed)
	paths := []string{SettingsPath()}
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		for _, p := range []string{shared, local} {
			if !samePath(p, SettingsPath()) {
				paths = append(paths, p)
			}
		}
	}
	for _, p := range paths {
		s, err := readKnownLayer(p)
		if err != nil {
			return nil, err
		}
		add(p, s)
	}
	if f := flagLayer(flag); f != nil {
		add(FlagPath, f)
	}
	if out.Listed == "" {
		out.Allow, out.Listed = theirs.Allow, theirs.Listed
	}
	return out, nil
}

// BlockMCP marks the servers that the settings do not let start. When they
// cannot be read, none does.
func BlockMCP(projectDir string, entries []mcp.Entry, flag ...*Settings) {
	p, err := MCPPolicy(projectDir, flag...)
	if err != nil {
		for i := range entries {
			entries[i].Blocked = "blocked, because the settings cannot be read: " + err.Error()
		}
		return
	}
	p.Block(entries, os.LookupEnv)
	blockOwnMCP(entries)
}
