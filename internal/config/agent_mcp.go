package config

import (
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/mcp"
)

// agentServer begins the name under which a server written out in a project's
// agent file is listed and approved: agent:AGENT:SERVER.
const agentServer = "agent:"

func agentServerName(agent, server string) string { return agentServer + agent + ":" + server }

// CheckAgentServers marks those of a project's agent file that the person has
// not approved as they are now. No setting approves one, neither by name nor
// all of them: those were written for the servers of .mcp.json.
func CheckAgentServers(projectDir, agent string, entries []mcp.Entry) {
	store, _, storeErr := readMCPApprovals()
	for i := range entries {
		e := &entries[i]
		hash, err := mcpApprovalHash(projectDir, e.Config)
		e.ApprovalHash = hash
		known := store.find(approvalProject(projectDir), agentServerName(agent, e.Name))
		if err = errors.Join(err, storeErr); err != nil {
			e.NeedsApproval, e.Reason = true, err.Error()
		} else if known == nil {
			e.NeedsApproval = true
		} else if !slices.Contains(known.Hashes, hash) {
			e.NeedsApproval, e.Reason = true, "it is not what was approved under this name"
		}
	}
}

// agentServers are the servers written out in the project's agent files.
func agentServers(projectDir string) (out []mcp.Entry) {
	if projectDir == "" {
		return nil
	}
	home, _ := os.UserHomeDir()
	for _, d := range agentdefs.Discover(agentdefs.Roots(Home(), home, ProjectFolders(projectDir)...)).Definitions {
		if d.Scope != agentdefs.ScopeProject || len(d.Servers) == 0 {
			continue
		}
		list := d.Entries()
		CheckAgentServers(projectDir, d.Name, list)
		BlockMCP(projectDir, list)
		for i := range list {
			list[i].Name, list[i].Agent = agentServerName(d.Name, list[i].Name), d.Name
		}
		out = append(out, list...)
	}
	return out
}

// MCPList is what there is to look at and to approve: MCPEntries, and the
// servers written out in the project's agent files, which start with their
// agents only.
func MCPList(projectDir string) ([]mcp.Entry, error) {
	entries, err := MCPEntries(projectDir)
	if err != nil {
		return nil, err
	}
	return append(entries, agentServers(projectDir)...), nil
}

func ofAgent(name string) bool { return strings.HasPrefix(name, agentServer) }
