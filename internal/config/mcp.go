package config

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
)

// appendNew appends the values not already in list.
//
//go:noinline
func appendNew(list []string, vals ...string) []string {
	for _, v := range vals {
		found := false
		for _, x := range list {
			if x == v {
				found = true
				break
			}
		}
		if !found {
			list = append(list, v)
		}
	}
	return list
}

// projectSettingsPaths are a project's shared and local settings files.
func projectSettingsPaths(projectDir string) (shared, local string) {
	dir := filepath.Join(projectDir, ProjectDir)
	return filepath.Join(dir, SettingsFile), filepath.Join(dir, LocalSettingsFile)
}

// MCPEntries returns the MCP servers configured for projectDir ("" = none),
// with Claude Code's scopes and precedence (local > project > user):
//
//	user     mcpServers in ~/.onlybash/settings.json and the managed file
//	project  <project>/.mcp.json, plus mcpServers in <project>/.onlybash/settings.json
//	local    mcpServers in <project>/.onlybash/settings.local.json
//	         (project, when git tracks that file)
//
// Project servers start only when approved by the user, local or managed
// settings (enableAllProjectMcpServers / enabledMcpjsonServers); the
// project's shared settings.json cannot approve them. A name approves the
// server as it was then (mcp_approval.go).
func MCPEntries(projectDir string, flag ...*Settings) ([]mcp.Entry, error) {
	user, err := readLayer(SettingsPath())
	if err != nil {
		return nil, err
	}
	managed, err := readLayer(ManagedSettingsPath())
	if err != nil {
		return nil, err
	}
	trusted := &Settings{}
	trusted.merge(user)
	project := map[string]mcp.ServerConfig{}
	local := map[string]mcp.ServerConfig{}
	source := ""
	var localNames []string
	if projectDir != "" {
		sharedPath, localPath := projectSettingsPaths(projectDir)
		shared, err := readLayer(sharedPath)
		if err != nil {
			return nil, err
		}
		loc, err := readLayer(localPath)
		if err != nil {
			return nil, err
		}
		trusted.merge(loc)
		localNames = loc.EnabledMcpjsonServers
		for k, v := range shared.MCPServers {
			project[k] = v
		}
		if loc.committed { // it came with the repository
			for k, v := range loc.MCPServers {
				project[k] = v
			}
			loc.MCPServers = nil
		}
		file, err := mcp.ReadProjectFile(projectDir)
		if err != nil {
			return nil, err
		}
		for k, v := range file {
			project[k] = v // .mcp.json wins over the shared settings file
		}
		local = loc.MCPServers
		source = filepath.Join(projectDir, mcp.ProjectFile)
	}
	if f := flagLayer(flag); f != nil {
		trusted.merge(f)
	}
	trusted.merge(managed)
	userServers := map[string]mcp.ServerConfig{}
	if !user.committed { // else it is the project's file, read above
		for k, v := range user.MCPServers {
			userServers[k] = v
		}
	}
	for k, v := range managed.MCPServers {
		userServers[k] = v
	}
	approval := mcp.Approval{
		EnableAll: trusted.EnableAllProjectMcpServers != nil && *trusted.EnableAllProjectMcpServers,
		Enabled:   trusted.EnabledMcpjsonServers,
		Disabled:  trusted.DisabledMcpjsonServers,
	}
	// Servers of enabled plugins come last; "plugin:<plugin>:<server>"
	// cannot collide with a configured name.
	entries := mcp.Merge(local, project, userServers, approval, source)
	checkMCPApprovals(projectDir, entries, approval, localNames)
	entries = append(entries, pluginServers(projectDir)...)
	for i := range entries {
		if e := &entries[i]; e.Scope != mcp.ScopeProject && slices.Contains(trusted.DisabledMcpServers, e.Name) {
			e.Config.Disabled = true
		}
		_, own := managed.MCPServers[entries[i].Name]
		entries[i].Managed = own && entries[i].Scope == mcp.ScopeUser
	}
	BlockMCP(projectDir, entries, flag...)
	return entries, nil
}

// TurnOffMCP switches off the entries that the person switched off by name,
// for servers that MCPEntries does not know, such as those of --plugin-dir.
func TurnOffMCP(projectDir string, entries []mcp.Entry, flag ...*Settings) {
	paths := []string{SettingsPath(), ManagedSettingsPath()}
	if projectDir != "" {
		_, local := projectSettingsPaths(projectDir)
		paths = append(paths, local)
	}
	var off []string
	for _, p := range paths {
		if s, err := readLayer(p); err == nil { // MCPEntries reports the others
			off = append(off, s.DisabledMcpServers...)
		}
	}
	if f := flagLayer(flag); f != nil {
		off = append(off, f.DisabledMcpServers...)
	}
	for i := range entries {
		if slices.Contains(off, entries[i].Name) {
			entries[i].Config.Disabled = true
		}
	}
}

// MCPEntry returns the merged config for one server by name.
func MCPEntry(projectDir, name string) (mcp.ServerConfig, bool) {
	entries, err := MCPEntries(projectDir)
	if err != nil {
		return mcp.ServerConfig{}, false
	}
	for _, e := range entries {
		if e.Name == name {
			return e.Config, true
		}
	}
	return mcp.ServerConfig{}, false
}

// SetMCPServer adds (cfg non-nil) or removes an MCP server in a scope:
// user writes ~/.onlybash/settings.json, local writes the project's
// settings.local.json, project writes the project's .mcp.json.
func SetMCPServer(scope mcp.Scope, projectDir, name string, cfg *mcp.ServerConfig) error {
	if !mcp.ValidName(name) {
		return errs.Errorf("invalid server name %q (letters, digits, - and _; no __)", name)
	}
	if cfg != nil {
		if err := cfg.Validate(); err != nil {
			return err
		}
		if strings.HasPrefix(cfg.Command, "-") {
			return errs.Errorf("%q is a flag, not a command", cfg.Command)
		}
	}
	value := ""
	if cfg != nil {
		b, err := json.Marshal(cfg.Written())
		if err != nil {
			return err
		}
		value = string(b)
	}
	switch scope {
	case mcp.ScopeUser:
		return setSettingAt(SettingsPath(), "mcpServers."+name, value)
	case mcp.ScopeLocal:
		_, local := projectSettingsPaths(projectDir)
		return setSettingAt(local, "mcpServers."+name, value)
	case mcp.ScopeProject:
		return mcp.WriteProjectFile(projectDir, name, cfg)
	}
	return errs.Errorf("unknown scope %q (want user, project or local)", scope)
}

// MCPServerIn is the server called name as a scope has it, also when another
// scope hides it.
func MCPServerIn(scope mcp.Scope, projectDir, name string) (mcp.ServerConfig, bool) {
	if scope == mcp.ScopeProject {
		servers, _ := mcp.ReadProjectFile(projectDir)
		c, ok := servers[name]
		return c, ok
	}
	path := SettingsPath()
	if scope == mcp.ScopeLocal {
		_, path = projectSettingsPaths(projectDir)
	}
	layer, err := readLayer(path)
	if err != nil {
		return mcp.ServerConfig{}, false
	}
	c, ok := layer.MCPServers[name]
	return c, ok
}

// SwitchMCP switches a server that is not a project's off or on in one project
// (its settings.local.json), or without a project in the user's settings.
func SwitchMCP(projectDir, name string, on bool) error {
	path := SettingsPath()
	if projectDir != "" {
		_, path = projectSettingsPaths(projectDir)
	}
	cur, err := readSettings(path)
	if err != nil {
		return err
	}
	off := slices.DeleteFunc(cur.DisabledMcpServers, func(n string) bool { return n == name })
	if !on {
		off = append(off, name)
	}
	value := ""
	if len(off) > 0 {
		b, _ := json.Marshal(off)
		value = string(b)
	}
	if err := setSettingAt(path, "disabledMcpServers", value); err != nil || !on {
		return err
	}
	// An imported server waits with "disabled" in the user's settings.
	if user, err := readSettings(SettingsPath()); err == nil && user.MCPServers[name].Disabled {
		if err := setSettingAt(SettingsPath(), "mcpServers."+name+".disabled", ""); err != nil {
			return err
		}
	}
	entries, err := MCPEntries(projectDir)
	for _, e := range entries {
		if e.Name == name && e.Config.Disabled {
			return errs.Errorf("%s is still off: its entry has \"disabled\": true, or your other settings name it in disabledMcpServers", name)
		}
	}
	return err
}

// nameProjectMCP adds a project server to enabledMcpjsonServers or
// disabledMcpjsonServers in the project's settings.local.json.
func nameProjectMCP(projectDir, name string, approve bool) error {
	_, path := projectSettingsPaths(projectDir)
	cur, err := readSettings(path)
	if err != nil {
		return err
	}
	remove := func(list []string) []string {
		var out []string
		for _, x := range list {
			if x != name {
				out = append(out, x)
			}
		}
		return out
	}
	enabled, disabled := remove(cur.EnabledMcpjsonServers), remove(cur.DisabledMcpjsonServers)
	if approve {
		enabled = append(enabled, name)
	} else {
		disabled = append(disabled, name)
	}
	enc := func(l []string) string {
		if len(l) == 0 {
			return ""
		}
		b, _ := json.Marshal(l)
		return string(b)
	}
	if err := setSettingAt(path, "enabledMcpjsonServers", enc(enabled)); err != nil {
		return err
	}
	return setSettingAt(path, "disabledMcpjsonServers", enc(disabled))
}
