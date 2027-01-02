package server

import (
	"slices"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// BrowserTurn is what a turn started from the browser UI runs with: the agent,
// flags and metadata of the conversation's newest turn that a client started,
// except what was about that turn's prompt. tasks are the conversation's turns,
// oldest first. ok is false when it has none to go on from.
func BrowserTurn(tasks []*core.Task) (agentID string, exec core.ExecutionConfig, meta map[string]string, ok bool) {
	last := clientTask(tasks)
	if last == nil || last.Metadata["no_session_persistence"] == "true" {
		return "", exec, nil, false
	}
	if now, _, _, err := standing(last, tasks); err == nil { // the turn itself says an error of its flags
		last = now
	}
	meta = NextTurnMetadata(last)
	delete(meta, "skip_critical_rm") // said for what a person watches in the terminal
	meta[InteractiveKey] = "true"    // somebody is there to be asked
	meta[core.MetaBrowser] = "true"
	return last.AgentID, last.Execution, meta, true
}

// PersonsTurn is the newest turn that a person typed in a terminal, of a
// conversation that a person began: nil for one that a program of the agent,
// another conversation or a schedule did. tasks are its turns, oldest first.
func PersonsTurn(tasks []*core.Task) *core.Task {
	typed := func(t *core.Task) bool { return typedByPerson(t) && t.Metadata[InteractiveKey] == "true" }
	tasks = slices.DeleteFunc(slices.Clone(tasks), func(t *core.Task) bool { return t.ParentTaskID != "" })
	if len(tasks) == 0 || !typed(tasks[0]) {
		return nil
	}
	for i := len(tasks) - 1; i >= 0; i-- {
		if t := tasks[i]; typed(t) && t.Metadata[core.MetaBrowser] == "" {
			return t
		}
	}
	return nil
}

// newFlags are the metadata keys of flags that a conversation begun from a
// browser does not take over from an earlier one.
var newFlags = [][2]string{
	{runtime.RestrictedKey, "--restricted"}, {promptsKey, "--permission-prompts"}, {ChannelsKey, "--channels"},
	{"disallowed_tools", "--disallowedTools"}, {"tools", "--tools"}, {"allowed_tools", "--allowedTools"}, {"settings", "--settings"},
	{"setting_sources", "--setting-sources"}, {core.MetaMainAgent, "--agent"}, {"agents", "--agents"}, {"system_prompt", "--system-prompt"},
	{"append_system_prompt", "--append-system-prompt"}, {"add_dirs", "--add-dir"}, {"mcp_config", "--mcp-config"},
	{"strict_mcp_config", "--strict-mcp-config"}, {"plugin_dirs", "--plugin-dir"}, {"bare", "--bare"}, {"safe_mode", "--safe-mode"},
	{"disable_skills", "--disable-slash-commands"}, {"require_hooks", "--require-hooks"}, {"no_session_persistence", "--no-session-persistence"},
}

// NewFlags are the flags of from that a new conversation in its folder begins
// without.
func NewFlags(from *core.Task) (flags []string) {
	for _, f := range newFlags {
		if from.Metadata[f[0]] != "" {
			flags = append(flags, f[1])
		}
	}
	return flags
}

// NewTurn is what the first turn of a conversation that a browser begins in
// folder runs with.
func NewTurn(folder string, mode core.PermissionMode, exec core.ExecutionConfig) (core.ExecutionConfig, map[string]string) {
	exec.PermissionMode = mode
	return exec, map[string]string{ProjectDirKey: folder, InteractiveKey: "true", core.MetaBrowser: "true", "no_approval_queue": "true"}
}
