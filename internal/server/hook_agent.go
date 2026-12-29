package server

import (
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

// hookAgentKey marks the subagent of an agent hook ("true").
const hookAgentKey = "hook_agent"

// forHook has a child ask nobody, whatever mode its parent is in, and start no
// agent.
func (d *delegator) forHook(meta map[string]string, exec *core.ExecutionConfig) {
	meta[hookAgentKey] = "true"
	exec.PermissionMode = narrowMode(d.parentMode(), core.PermDontAsk, "")
	meta[metaModeCeiling] = string(exec.PermissionMode)
	delete(meta, PromptUserKey)
	meta["disallowed_tools"] = strings.TrimPrefix(meta["disallowed_tools"]+"\nAgent\nspawn_session", "\n")
}
