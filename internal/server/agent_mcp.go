package server

import (
	"slices"
	"strconv"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
)

// Servers written out in mcpServers of an agent's file start for that agent
// only, and end with the last run of it. With --agent they are the
// conversation's, and stay as the configured ones do.

// writtenOut are the servers that the file describes, for a run in dir. One of
// a file that is not the person's own waits until they approved what it is.
func (x *extensions) writtenOut(file *agentdefs.Definition, task *core.Task, dir string) []mcp.Entry {
	if len(file.Servers) == 0 || file.Scope != agentdefs.ScopeFlag && task.Metadata["strict_mcp_config"] == "true" {
		return nil
	}
	list := file.Entries()
	if file.Scope != agentdefs.ScopeUser && file.Scope != agentdefs.ScopeFlag {
		config.CheckAgentServers(folderOf(file.Added, dir), file.Name, list)
	}
	config.BlockMCP(dir, list, taskFlag(task))
	return list
}

// ownServers are the names of those that start with the agent, and why the
// others do not.
func (d *delegator) ownServers(x *extensions, file *agentdefs.Definition) (names, warnings []string) {
	for _, e := range x.writtenOut(file, d.parent, x.projectDir(settingsDir(d.parent))) {
		if why := notNow(&e); why != "" {
			if e.NeedsApproval && e.Blocked == "" && !e.Config.Disabled {
				why = "waits for your approval: /mcp approve agent:" + file.Name + ":" + e.Name
				if file.Added != "" {
					why += " in a conversation in " + file.Added
				}
			}
			warnings = append(warnings, "mcpServers: "+strconv.Quote(e.Name)+" "+why)
		} else {
			names = append(names, e.Name)
		}
	}
	return names, warnings
}

// notNow says why a server does not start, "" when it does.
func notNow(e *mcp.Entry) string {
	switch {
	case e.Blocked != "":
		return "is " + e.Blocked
	case e.Config.Disabled:
		return "is off"
	case e.NeedsApproval:
		return "waits for your approval (/mcp)"
	}
	return ""
}

// runServers are the servers of the agent that task runs as. The file is read
// anew each time: what it says now is what has to be approved.
func (e *Executor) runServers(task *core.Task) []mcp.Entry {
	path := task.Metadata[agentServersKey]
	if path == "" {
		return nil
	}
	file, err := e.agents(task).Find(task.Metadata[agentDefinitionKey])
	if err != nil || file == nil || file.Path != path {
		return nil
	}
	x := e.srv.ext
	list := x.writtenOut(file, task, x.projectDir(task.Metadata[ProjectDirKey]))
	for i := range list {
		if list[i].Holder = task.ID; task.Metadata[mainAgentWas] != "" {
			list[i].Holder = "main"
		}
	}
	return list
}

// withOwn adds an agent's own servers. One that may start takes the place of a
// configured one of its name.
func withOwn(entries, own []mcp.Entry) []mcp.Entry {
	for _, o := range own {
		i := slices.IndexFunc(entries, func(e mcp.Entry) bool { return e.Name == o.Name })
		switch {
		case i < 0:
			entries = append(entries, o)
		case notNow(&o) == "":
			entries[i] = o
		}
	}
	return entries
}
