package server

import (
	"context"
	"encoding/json"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// BashFor returns the function behind `onlybash mcp serve`: it runs a command
// in dir with the permission rules, the hooks and the sandbox that the settings
// have for it, read anew for each call. The program that calls asks its own
// person, so what no rule and no hook refuses runs. end stops the async hooks.
func BashFor(cfg *config.Config, dir string) (run func(ctx context.Context, args json.RawMessage) (text string, isError bool), end func()) {
	e := &Executor{srv: &Server{Config: cfg, sandboxProber: sandbox.NewProber(sandbox.HelperCommand())}}
	session := &core.Session{ID: core.NewID(core.PrefixSession)} // for the hooks
	engine := runtime.NewEngine(runtime.Options{})
	return func(ctx context.Context, args json.RawMessage) (string, bool) {
		task := &core.Task{Metadata: map[string]string{ProjectDirKey: dir}}
		perms, err := taskPermissionSettings(task)
		if err != nil {
			return err.Error(), true
		}
		run := &runtime.Config{Workspace: dir, Rules: taskPermissionRules(task, perms), ExtraDirs: taskExtraDirs(task, perms)}
		applyPermissionSettings(run, perms)
		run.Execution.PermissionMode = core.PermBypass
		ex, network, err := e.executorFor(ctx, &core.Agent{}, dir, core.PermBypass, run.ExtraDirs, sandboxDirs(task), nil, asked{dir: dir}, false)
		if err != nil {
			return err.Error(), true
		}
		defer func() { _ = ex.Close() }()
		run.Executor, run.Network = ex, network
		run.NetworkOff = !network && config.SandboxNetworkOff(nil)
		run.Sandbox = SandboxInfo(ex, sandboxDirs(task))
		run.Session = session
		on := hooks.NewRunner(hooks.Load(dir, nil), dir, func(rule, tool string, input json.RawMessage) bool {
			return runtime.HookRuleMatches(rule, tool, input, dir)
		})
		on.Alone, on.Async, on.Session = true, &e.asyncHooks, session.ID
		run.Hooks = on
		return engine.RunServed(ctx, run, args)
	}, e.asyncHooks.Close
}
