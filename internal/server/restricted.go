package server

import (
	"context"
	"errors"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/store"
)

func restricted(task *core.Task) bool {
	return task != nil && task.Metadata[runtime.RestrictedKey] == "true"
}

// restrict makes a run in a --restricted session a restricted one, whatever
// its client sent: a session is so from the first turn with the flag on, and
// with it its copies and, by restrictionKeys, its subagents. It is called
// before anything is read from the task's settings.
func (e *Executor) restrict(ctx context.Context, task *core.Task, session *core.Session) error {
	if err := e.limitsOf(ctx, task, session); err != nil {
		return err
	}
	on := restricted(task) || session.Restricted
	if !on && session.CopyOf != "" {
		from, err := e.srv.Store.GetSession(ctx, session.CopyOf)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return errs.Errorf("nothing was run: it could not be read whether the conversation this one was copied from is restricted: %w", err)
		}
		on = err == nil && from.Restricted
	}
	if !on {
		return nil
	}
	if !session.Restricted {
		if !e.changeSession(context.WithoutCancel(ctx), session.ID, func(s *core.Session) { s.Restricted = true }) {
			return errors.New("nothing was run: it could not be saved that this conversation is restricted")
		}
		now, err := e.srv.Store.GetSession(ctx, session.ID)
		if err != nil {
			return err
		}
		*session = *now
	}
	if task.Metadata == nil {
		task.Metadata = map[string]string{}
	}
	restrictMeta(task.Metadata)
	return nil
}

// restrictMeta gives a turn's metadata all that --restricted means.
func restrictMeta(meta map[string]string) {
	// --bare leaves out skills, instruction files, memory, and the MCP servers
	// that --mcp-config does not name; hooksFor keeps the hooks of the
	// administrator and of --settings.
	for k, v := range map[string]string{runtime.RestrictedKey: "true", "bare": "true", "setting_sources": "none",
		"strict_mcp_config": "true", "disable_skills": "true"} {
		meta[k] = v
	}
	delete(meta, "plugin_dirs")
	delete(meta, "channels") // no messages from outside
}

// applyRestricted takes from a run what works outside its tools: messages from
// and to others, sessions and reminders of its own, workflows and worktrees.
func applyRestricted(cfg *runtime.Config, task *core.Task) {
	if !restricted(task) {
		return
	}
	cfg.Restricted, cfg.NoBypass, cfg.NoWorkflows = true, true, true
	cfg.Skills, cfg.SkillsAgain, cfg.SkillsBelow, cfg.NoSkillCommands = nil, nil, nil, true
	cfg.Remind, cfg.Team, cfg.Messenger, cfg.Spawner, cfg.ControlSocket = nil, nil, nil, nil, ""
	cfg.Languages, cfg.PluginBins, cfg.AutoMemory, cfg.Worktrees = nil, nil, nil, nil
	if cfg.Sandbox != nil {
		cfg.Sandbox.AllowUnsandboxed = false
		cfg.Sandbox.Excluded = nil // sandbox.excludedCommands: nothing leaves it, whoever listed it
	}
	cfg.NoWeb = !runtime.NamesTool(task.Metadata["tools"], "web_fetch") && !runtime.NamesTool(task.Metadata["tools"], "web_search")
}

// restrictedExecutor is the executor of a restricted run that may use bash:
// in the sandbox, or none.
func (e *Executor) restrictedExecutor(ctx context.Context, policy sandbox.Policy, extraDirs []string, flag *config.Settings) (sandbox.Executor, bool, error) {
	st, network, err := config.RestrictedSandbox(flag)
	if err != nil {
		return nil, false, err
	}
	dataDir, err := e.srv.DataDir()
	if err != nil {
		return nil, false, err
	}
	policy.Network, policy.Hosts = network, nil
	ex, err := ConfinedExecutor(ctx, st, policy, extraDirs, dataDir, e.srv.sandboxProber)
	if err != nil {
		return nil, false, errs.Errorf("nothing was run: --restricted lets bash run only in the command sandbox: %w", err)
	}
	return ex, network, nil
}

// noMessages refuses a message of another agent, program or machine to a
// restricted session.
func (e *Executor) noMessages(ctx context.Context, sessionID string) error {
	s, err := e.srv.Store.GetSession(ctx, sessionID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil
	case err != nil:
		return err
	case s.Restricted:
		return errors.New("this conversation is restricted (--restricted): it takes no messages from others")
	}
	return nil
}
