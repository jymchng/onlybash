package agentdefs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/jymchng/onlybash/internal/mcp"
)

// readServers reads mcpServers with more in it than names: a list of names
// and of servers written out, or a map of servers. One that cannot be read
// is left out with a warning.
func (d *Definition) readServers(raw json.RawMessage, err error) {
	warn := func(name string, why any) {
		d.Warnings = append(d.Warnings, fmt.Sprintf("mcpServers: %s is not started: %v", cut(oneLine(name), 80), why))
	}
	if err != nil {
		warn("a server written out here", err)
		return
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		list = []json.RawMessage{raw}
	}
	for _, item := range list {
		var name string
		var servers map[string]json.RawMessage
		if json.Unmarshal(item, &name) == nil {
			d.MCPServers = append(d.MCPServers, names(name)...)
			continue
		}
		if err := json.Unmarshal(item, &servers); err != nil {
			warn("a server written out here", err)
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(servers)) {
			var c mcp.ServerConfig
			err := json.Unmarshal(servers[name], &c)
			switch {
			case !mcp.ValidName(name):
				warn(name, "a name has letters, digits, - and _, at most 48, and no __")
			case err != nil || bytes.Equal(servers[name], []byte("null")):
				warn(name, "expected its type, command or url")
			case c.OAuthEnabled(): // a sign-in is stored for a server of the configuration
				warn(name, "it signs in with OAuth. Put it into the MCP configuration, and only its name here")
			case c.Validate() != nil:
				warn(name, c.Validate())
			default:
				if d.Servers == nil {
					d.Servers = map[string]mcp.ServerConfig{}
				}
				d.Servers[name] = c
			}
		}
	}
}

// Entries are the servers written out in the file, by name. Nothing here says
// that they may start.
func (d *Definition) Entries() (out []mcp.Entry) {
	scope := mcp.ScopeProject
	switch d.Scope {
	case ScopeUser:
		scope = mcp.ScopeUser
	case ScopeFlag:
		scope = mcp.ScopeDynamic
	}
	for _, name := range slices.Sorted(maps.Keys(d.Servers)) {
		out = append(out, mcp.Entry{Name: name, Scope: scope, Config: d.Servers[name], Source: d.Path})
	}
	return out
}
