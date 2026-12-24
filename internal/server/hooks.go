package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
)

// RequireHooksKey is the task metadata key ("true") that fails a run before
// its first model call when a configured hook would not run
// (--require-hooks).
const RequireHooksKey = "require_hooks"

// settingSources are the settings files a task may use (metadata
// setting_sources); nil for all.
func settingSources(task *core.Task) []string {
	raw := task.Metadata["setting_sources"]
	var out []string
	for _, s := range strings.Split(raw, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 && raw != "" {
		return []string{"none"}
	}
	return out
}

// hooksFor returns the hooks a person approved for a run (nil when there are
// none) and records those that are held back. Settings and approvals are
// read here, once per run, so a decision applies from the next run. It never
// asks: nobody may be attached.
//
// Hooks run on the per-user daemon only. A shared server must not run
// commands from files its callers name.
func (e *Executor) hooksFor(ctx context.Context, task *core.Task, session *core.Session, workdir string, depth int) (runtime.HookRunner, error) {
	require := task.Metadata[RequireHooksKey] == "true"
	x := e.srv.ext
	switch {
	case x == nil || !x.localProjects:
		if require {
			return nil, errors.New("hooks are required, but this server runs none (only the per-user daemon does)")
		}
		return nil, nil
	case task.Metadata["bare"] == "true":
		if require {
			return nil, errors.New("hooks are required, but none run with --bare")
		}
		return nil, nil
	}
	dir := x.projectDir(settingsDir(task))
	set := hooks.Load(dir, settingSources(task), taskFlag(task))
	if raw := task.Metadata["plugin_dirs"]; raw != "" {
		list, _ := config.DirPlugins(ctx, strings.Split(raw, "\n"), dir)
		set.AddPluginDirs(list)
	}
	approved := false
	for _, src := range set.Sources {
		switch src.Status {
		case hooks.StatusApproved:
			approved = true
			continue
		case hooks.StatusDenied, hooks.StatusDisabled:
			continue // the person knows
		}
		if depth == 0 { // a subagent's are its parent's
			e.recordEvent(ctx, task, session, core.Event{Type: "hooks.withheld", Data: map[string]any{
				"file": src.Label(), "count": max(1, len(src.Handlers)), // a changed plugin's are not read
				"reason": string(src.Status),
			}})
		}
	}
	if require {
		if err := set.Missing(); err != nil {
			return nil, err
		}
	}
	if !approved {
		return nil, nil
	}
	run := hooks.NewRunner(set, workdir, func(rule, tool string, input json.RawMessage) bool {
		return runtime.HookRuleMatches(rule, tool, input, workdir)
	})
	if flag := taskFlag(task); flag != nil {
		run.Env = flag.Env
	}
	run.Async, run.Session = &e.asyncHooks, session.ID
	for up := task; up.ParentTaskID != ""; { // to the conversation it works for
		parent, err := e.srv.Store.GetTask(ctx, up.ParentTaskID)
		if err != nil {
			break
		}
		up, run.Session = parent, parent.SessionID
	}
	return run, nil
}

// Hooks implements api.Extensions.
func (x *extensions) Hooks(_ context.Context, rawDir string) api.HookList {
	if !x.localProjects {
		return api.HookList{Set: hooks.Set{Sources: []hooks.Source{}, Problems: []string{"this server runs no hooks: only the per-user daemon does"}}}
	}
	set := hooks.Load(x.projectDir(rawDir), nil)
	return api.HookList{Set: *set, Pending: set.PendingCount()}
}
