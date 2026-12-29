package server

import (
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// hookAgentKey marks the subagent of an agent hook ("true").
const hookAgentKey = "hook_agent"

// forHook has a child ask nobody, whatever mode its parent is in, and gives it
// only tools to look with: none that starts an agent or writes to others.
func (d *delegator) forHook(meta map[string]string, exec *core.ExecutionConfig) {
	meta[hookAgentKey] = "true"
	exec.PermissionMode = narrowMode(d.parentMode(), core.PermDontAsk, "")
	meta[metaModeCeiling] = string(exec.PermissionMode)
	delete(meta, PromptUserKey)
	meta[runtime.AgentToolsKey] = strings.TrimPrefix(meta[runtime.AgentToolsKey]+"\n"+runtime.HookAgentTools, "\n")
}
