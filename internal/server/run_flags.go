package server

import (
	"slices"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Task metadata of the flags of card P18; a subagent has them, too.
const (
	safeModeKey = "safe_mode"          // --safe-mode
	betasKey    = "betas"              // --betas
	promptsKey  = "permission_prompts" // --permission-prompts
)

// Task metadata of one run only.
const (
	setupKey      = "setup"       // --init, --maintenance: the trigger of the Setup hooks
	setupOnlyKey  = "setup_only"  // --init-only
	hookEventsKey = "hook_events" // --include-hook-events
	noPromptKey   = "no_prompt"   // -p without a prompt: a SessionStart hook supplies it
)

// setupHooks sets which Setup hooks a run begins with.
func setupHooks(cfg *runtime.Config, task *core.Task) {
	if s := task.Metadata[setupKey]; s == runtime.SetupInit || s == runtime.SetupMaintenance {
		cfg.Setup = s
	}
	cfg.SetupOnly = task.Metadata[setupOnlyKey] == "true"
	cfg.NoPrompt = task.Metadata[noPromptKey] == "true"
}

// showHooks says of which hook events the client prints what a hook said.
func showHooks(task *core.Task) func(event string) bool {
	if task.Metadata[core.MetaDescribe] != "true" {
		return nil
	}
	all := task.Metadata[hookEventsKey] == "true"
	return func(event string) bool {
		return all || slices.Contains([]string{hooks.SessionStart, hooks.Setup}, event)
	}
}

// customized reports whether a run loads what the person has added to
// OnlyBash: skills, instruction files, memory, plugins, agents and hooks.
func customized(task *core.Task) bool {
	return task.Metadata["bare"] != "true" && task.Metadata[safeModeKey] != "true"
}
