package server

import (
	"maps"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// disallowedFromKey says which agent file a rule in disallowed_tools comes
// from, for refusals: a line "path<tab>rule" each. It restricts nothing.
const disallowedFromKey = "disallowed_tools_from"

// restrictionKeys are the per-task settings that only take something away:
// the deny rules of --disallowedTools, the tool list of --tools, --bare, and
// which settings files, MCP servers and skills a run may use. What a run was
// granted (allowed_tools, add_dirs, …) is not among them. --betas and
// --append-subagent-system-prompt go the same way, and so does
// --exclude-dynamic-system-prompt-sections. A subagent thinks if its
// conversation does.
var restrictionKeys = []string{"disallowed_tools", disallowedFromKey, "tools", "bare", "disable_skills",
	"setting_sources", flagKey, "mcp_config", "strict_mcp_config", runtime.AgentToolsKey, agentDefinitionKey, agentsKey, RequireHooksKey, NoSpendingKey,
	safeModeKey, betasKey, "thinking", promptsKey, runtime.SubagentPromptKey, runtime.MovedSectionsKey, sandboxDirsKey, onlyReadsKey, runtime.RestrictedKey, core.MetaSkillsGrantNothing}

// onlyReadsKey is task metadata: the agent is made to only read, and so are
// those it starts (runtime.Config.OnlyReads).
const onlyReadsKey = "only_reads"

// flagKey is task metadata: the --settings layer of the conversation, as
// config.TaskFlag writes it. A subagent has it like the settings files.
const flagKey = "settings"

// taskFlag is a task's --settings layer, nil for none. A run whose layer
// cannot be read does not start (taskPermissionSettings).
func taskFlag(task *core.Task) *config.Settings {
	if task == nil {
		return nil
	}
	s, err := config.ParseTaskFlag(task.Metadata[flagKey], false)
	if err != nil {
		return nil
	}
	return s
}

// NoSpendingKey is the task metadata of a --no-session-persistence run: what
// it, its subagents and the calls made for its session cost is recorded
// nowhere (PRD-078). It is not no_session_persistence, which stream-json
// input leaves out and which /btw uses for its copy of a conversation.
const NoSpendingKey = "no_spending"

// inheritRestrictions copies a run's restrictions onto a task that acts for
// it, so spawning a subagent or sending a message is not a way around them.
func inheritRestrictions(meta map[string]string, from *core.Task) {
	for _, k := range restrictionKeys {
		if v := from.Metadata[k]; v != "" {
			meta[k] = v
		}
	}
}

// keepsCeiling reports whether the ceiling of a session's last turn holds for
// what goes on from it without the person: it is still that phase's subagent, or
// an agent in a narrower mode, or its program, asked for the turn, or it began by
// itself after such a one.
func keepsCeiling(last *core.Task) bool {
	md := last.Metadata
	return md["delegated"] == "true" || md[core.MetaWorkflowRunID] == "" && (md["message_from"] != "" || md[core.MetaFromProgram] != "" || md[core.MetaWake] != "")
}

// withoutCeiling is a session's last turn as one without a limit of its own.
func withoutCeiling(last *core.Task) *core.Task {
	k := *last
	k.Metadata = maps.Clone(k.Metadata)
	delete(k.Metadata, metaModeCeiling)
	delete(k.Metadata, core.MetaSkillsGrantNothing)
	return &k
}

// inheritCeiling copies a phase's permission-mode ceiling onto a subagent's
// task, unless the person chose a mode during the workflow, which lifts the
// ceiling from the phase as well. That skills grant nothing goes along.
func inheritCeiling(meta map[string]string, from *core.Task, modes *runtime.Modes) {
	if c := from.Metadata[metaModeCeiling]; c != "" && !modes.OverridesCeiling(from.SessionID) {
		meta[metaModeCeiling] = c
	}
	if v := from.Metadata[core.MetaSkillsGrantNothing]; v != "" {
		meta[core.MetaSkillsGrantNothing] = v
	}
}
