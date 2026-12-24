package runtime

import "strings"

// AgentToolsKey is the task metadata with the tool lists of agent
// definition files (PRD-066): one line per ancestor that has one, comma
// separated. A tool is offered only if every line allows it. Unlike the
// metadata "tools", the lists cover MCP tools, by their real
// mcp__server__tool name.
const AgentToolsKey = "agent_tools"

// IsBuiltinTool reports whether name is one of OnlyBash's own tools.
func IsBuiltinTool(name string) bool { return builtinNames[name] }

// agentToolAllowed reports whether the run's agent_tools allow a tool.
func agentToolAllowed(cfg *Config, name string) bool {
	if cfg.Task == nil {
		return true
	}
	spec, restricted := cfg.Task.Metadata[AgentToolsKey]
	if !restricted {
		return true
	}
	for _, line := range strings.Split(spec, "\n") {
		allowed := false
		for _, n := range strings.Split(line, ",") {
			n = strings.TrimSpace(n)
			if strings.HasPrefix(name, "mcp__") {
				allowed = allowed || strings.HasPrefix(n, "mcp__") && mcpRuleMatches(n, name)
			} else {
				allowed = allowed || n == name || n == "read" && name == viewImageName
			}
		}
		if !allowed {
			return false
		}
	}
	return true
}

// agentExternalTools is the run's MCP tools without those agent_tools leaves
// out. Everything that reaches an MCP tool starts from this list, so one
// offered on demand (PRD-068) is filtered like one that is registered.
func agentExternalTools(cfg *Config) []ExternalTool {
	var out []ExternalTool
	for _, x := range cfg.ExternalTools {
		if agentToolAllowed(cfg, x.Schema.Name) {
			out = append(out, x)
		}
	}
	return out
}

// keepAgentTools removes the tools agent_tools leaves out. The tools that
// end a run stay, and so does "mcp" (PRD-068), which reaches only what
// agentExternalTools kept.
func keepAgentTools(r *toolRegistry, cfg *Config) {
	for _, name := range append([]string(nil), r.order...) {
		if name != "finish" && name != structuredToolName && name != mcpToolName && name != resourcesName && !agentToolAllowed(cfg, name) {
			r.remove(name)
		}
	}
}
