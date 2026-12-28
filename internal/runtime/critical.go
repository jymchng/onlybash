package runtime

// Removals nobody approves in advance (PRD-075): rm and rmdir on the home
// folder, the disk or the working folder. Bypass mode asks here too.

import (
	"context"
	"errors"
	"os"

	goruntime "runtime"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/rmcheck"
)

// Task metadata for these removals. A client sets the first two from the
// environment it was started in, never from a settings file.
const (
	// SkipCriticalRmKey ("true") lets bypass mode run them without asking.
	SkipCriticalRmKey = "skip_critical_rm"
	// SkipMountedRmKey ("true") leaves mounted drives out of the check.
	SkipMountedRmKey = "skip_mounted_rm"
	// UnattendedKey ("true") marks a task started in the background: these
	// removals are refused, not left waiting for somebody to look, and auto
	// mode does not ask about what it blocked (PRD-076).
	UnattendedKey = "unattended"
	// SubagentPromptKey is what --append-subagent-system-prompt adds to the
	// system prompt of every subagent.
	SubagentPromptKey = "append_subagent_system_prompt"
)

const criticalAction = "critical_removal"

//go:noinline
func taskFlag(cfg *Config, key string) bool {
	return cfg.Task != nil && cfg.Task.Metadata[key] == "true"
}

// criticalRemoval says why command is one of these removals, or "". It is
// "" as well when the person turned the question off and bypass mode is on.
func criticalRemoval(cfg *Config, command string) string {
	if effectiveMode(cfg) == core.PermBypass && taskFlag(cfg, SkipCriticalRmKey) {
		return ""
	}
	home, _ := os.UserHomeDir()
	return rmcheck.Check(command, rmcheck.Env{
		Dir: cfg.Workspace, Home: home, Extra: cfg.ExtraDirs, GOOS: goruntime.GOOS,
		MountedOff: taskFlag(cfg, SkipMountedRmKey),
	})
}

// permitCritical lets a person decide about one such removal. Nil approves
// this one call.
func (e *EngineImpl) permitCritical(ctx context.Context, cfg *Config, command, why string) *toolResult {
	no := func(because string) *toolResult {
		r := errorResult("%s. The command was not run: %s. Do not try to get the same effect another way. Name the exact folders to remove, or tell the user the whole command, so that they can run it themselves.", why, because)
		return &r
	}
	mode := effectiveMode(cfg)
	switch {
	case mode == core.PermPlan:
		return no("plan mode is on")
	case mode == core.PermDontAsk:
		return no("it always needs the user's approval, and don't ask mode never asks")
	}
	// A PermissionRequest hook may refuse, never approve.
	if r, done := e.permissionHook(ctx, cfg, true, ""); done && r != nil {
		return r
	}
	if name := promptToolName(cfg); name != "" && mode != core.PermAuto {
		return e.askPromptTool(ctx, cfg, name, permExec, "bash", command)
	}
	if taskFlag(cfg, UnattendedKey) {
		return no("it always needs the user's approval, and nobody is asked in the background")
	}
	r, _ := e.askOnce(ctx, cfg, onceQuestion{
		action: criticalAction, header: "Dangerous removal",
		text:   visibleCommand(command) + "\n\n" + visibleCommand(why) + ".",
		refuse: func(because string) *toolResult { return no("it always needs the user's approval, and " + because) },
	})
	return r
}

// asksAnyway reports a change that a careful run asks about in every mode.
func (cfg *Config) asksAnyway(class permClass, detail string) bool {
	return cfg.careful && (class == permEdit || class == permExternal || class == permExec && !readOnlyCommand(detail, cfg.Workspace))
}

// permitCareful lets a person decide about one such change. Nil approves this
// one call.
func (e *EngineImpl) permitCareful(ctx context.Context, cfg *Config, class permClass, tool, detail string) *toolResult {
	no := func(because string) *toolResult {
		r := errorResult("Changing settings always needs the user's approval, and %s. Nothing was changed. Show the user the change, so that they can make it.", because)
		return &r
	}
	mode := effectiveMode(cfg)
	if mode == core.PermDontAsk {
		return no("don't ask mode never asks")
	}
	// A PermissionRequest hook may refuse, never approve.
	if r, done := e.permissionHook(ctx, cfg, true, ""); done && r != nil {
		return r
	}
	if name := promptToolName(cfg); name != "" && mode != core.PermAuto {
		return e.askPromptTool(ctx, cfg, name, class, tool, detail)
	}
	if taskFlag(cfg, UnattendedKey) {
		return no("nobody is asked in the background")
	}
	r, _ := e.askOnce(ctx, cfg, onceQuestion{action: tool, header: "Change settings", text: visibleCommand(detail), refuse: no})
	return r
}

// onceQuestion asks a person about one action that no rule, hook or earlier
// answer can approve.
type onceQuestion struct {
	action string // core.Question.Action, and the approval's action
	header string
	text   string // what is to happen, and why it is asked
	refuse func(because string) *toolResult
}

// askOnce puts q to the person, or to the approval queue when the run has
// one and no person. Nil approves this one call; nothing is remembered. by
// is who decided: person, queue, policy (nobody could) or none (it failed).
func (e *EngineImpl) askOnce(ctx context.Context, cfg *Config, q onceQuestion) (r *toolResult, by string) {
	ask := permissionPrompt(cfg)
	if ask == nil {
		if cfg.Approvals == nil || e.approvalPolicy(cfg) == core.ApprovalNever {
			return q.refuse("nobody can be asked here"), "policy"
		}
		if err := e.gate(ctx, cfg, q.action, q.text); err != nil {
			return q.refuse(err.Error()), "queue"
		}
		return nil, "queue"
	}
	question := core.Question{
		Kind:     core.QuestionPermission,
		Action:   q.action,
		Header:   q.header,
		Question: q.text + "\n\nDo you want to proceed?",
		Options: []core.QuestionOption{
			{Label: approveOnce, Scope: core.ScopeOnce},
			{Label: "No, and tell OnlyBash what to do differently (esc)", Scope: core.ScopeNo},
		},
	}
	a, comment, err := askPermission(ctx, ask, question)
	switch {
	case errors.Is(err, ErrDeclined):
		return stopResult(), "person"
	case err != nil:
		return q.refuse("the prompt failed: " + err.Error()), "none"
	case a == approveOnce:
		return nil, "person"
	}
	return declineResult(a, comment), "person"
}
