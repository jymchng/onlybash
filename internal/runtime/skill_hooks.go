package runtime

import (
	"cmp"
	"context"
	"encoding/json"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/skills"
)

// Who had a skill load, as PreSkillShellCommand hooks are told.
const (
	byPerson = "user"
	byModel  = "claude"
	byOther  = "other"
)

// typedBy says who wrote a prompt that names a skill.
func typedBy(cfg *Config) string {
	switch {
	case cfg.Task == nil:
	case cfg.Task.Metadata[core.MetaReminder] != "", cfg.Task.Metadata[core.MetaSpawnedBy] != "", cfg.Task.Metadata[core.MetaSpawnedByHost] != "":
		return byModel
	case isSubagent(cfg) || cfg.Task.Metadata["message_from"] != "" || cfg.Task.Metadata[core.MetaFromProgram] != "":
		return byOther
	}
	return byPerson
}

// skillHook is what the PreSkillShellCommand hooks said about one command.
type skillHook struct {
	refused string // why it must not run
	failed  string // a hook that did not answer, so that it runs anyway
}

// skillCommandHook asks them about a command that may run otherwise. They
// can refuse it, and err stops the skill.
func (e *EngineImpl) skillCommandHook(ctx context.Context, cfg *Config, ws *Workspace, sk *skills.Skill, command, by string) (skillHook, error) {
	args, _ := json.Marshal(map[string]string{"command": command})
	input := hooks.NormalizeInput("bash", args) // as PreToolUse gets it
	if cfg.Hooks == nil || !cfg.Hooks.Matches(hooks.PreSkillShellCommand, "bash", input) {
		return skillHook{}, nil
	}
	source := string(sk.Scope)
	switch sk.Scope {
	case skills.ScopeUser, skills.ScopeProject:
		source += "Settings"
	case skills.ScopeManaged:
		source = "policySettings"
	case skills.ScopeBundled:
		source = "builtin"
	}
	req := e.hookRequest(cfg, hooks.PreSkillShellCommand)
	req.Tool, req.ToolCallID, req.Input = "bash", core.NewID("skillcmd_"), input
	req.More = map[string]any{"command_name": sk.Name, "command_source": source, "invoked_by": by}
	out := e.runHooks(ctx, cfg, req)
	if err := ctx.Err(); err != nil {
		return skillHook{}, err
	}
	if out.Stop {
		return skillHook{}, errs.Errorf("Operation stopped by hook: %s", hookText(ws, cmp.Or(out.StopReason, "it gave no reason")))
	}
	if out.Decision == hooks.Block {
		why := hookText(ws, out.Reason)
		e.emit(cfg, "skill.command", map[string]any{"skill": sk.Name, "command": command, "not_run": why})
		return skillHook{refused: "[not run: blocked by hook: " + why + "]"}, nil
	}
	return skillHook{failed: out.Failed}, nil
}
