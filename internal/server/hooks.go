package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/store"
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
//
// known are the skills the run has. Their hooks begin when the returned
// function is told that one is used. The monitors are the plugins' that the
// same rules let run.
func (e *Executor) hooksFor(ctx context.Context, task *core.Task, session *core.Session, workdir string, depth int, known []skills.Skill) (_ runtime.HookRunner, use func(skill string), monitors []*hooks.Monitor, _ error) {
	require := task.Metadata[RequireHooksKey] == "true"
	x := e.srv.ext
	switch {
	case x == nil || !x.localProjects:
		if require {
			return nil, nil, nil, errors.New("hooks are required, but this server runs none (only the per-user daemon does)")
		}
		return nil, nil, nil, nil
	case task.Metadata["bare"] == "true" && !restricted(task):
		if require {
			return nil, nil, nil, errors.New("hooks are required, but none run with --bare")
		}
		return nil, nil, nil, nil
	}
	dir := x.projectDir(settingsDir(task))
	set := hooks.Load(dir, settingSources(task), taskFlag(task))
	safe := task.Metadata[safeModeKey] == "true"
	if safe {
		set = hooks.Load(dir, []string{"none"}, nil) // the managed ones
	}
	if raw := task.Metadata["plugin_dirs"]; raw != "" && !safe {
		list, _ := config.DirPlugins(ctx, strings.Split(raw, "\n"), dir)
		set.AddPluginDirs(list)
	}
	set.AddFiles(hooks.SkillHooks(known))
	if path := task.Metadata[agentHooksKey]; path != "" {
		defs := slices.DeleteFunc(e.agentDefs(task).Definitions, func(d agentdefs.Definition) bool { return d.Path != path })
		set.AddFiles(hooks.AgentHooks(defs))
	}
	if depth > 0 {
		set.Subagent()
	}
	if task.Metadata[hookAgentKey] == "true" {
		set.ForHookAgent()
	}
	owner := e.conversation(ctx, task, session)
	withheld := func(src *hooks.Source) {
		e.recordEvent(ctx, task, session, core.Event{Type: "hooks.withheld", Data: map[string]any{
			"file": src.Label(), "count": max(1, len(src.Handlers)), // a changed plugin's are not read
			"reason": string(src.Status), "kind": src.Kind, "how": hooks.HowTo(*src),
		}})
	}
	use = func(name string) {
		src := set.Skill(name)
		if src == nil || e.usedSkills.Has(owner, src.Path) {
			return
		}
		e.usedSkills.Use(owner, src.Path)
		if src.Status != hooks.StatusApproved && src.Status != hooks.StatusDenied && src.Status != hooks.StatusDisabled {
			withheld(src)
		}
	}
	approved := false
	for i := range set.Sources {
		src := &set.Sources[i]
		switch src.Status {
		case hooks.StatusApproved:
			approved = true
			continue
		case hooks.StatusDenied, hooks.StatusDisabled:
			continue // the person knows
		}
		// A subagent's are its parent's, and a skill's count when it is used.
		if src.Kind == hooks.KindAgent || depth == 0 && src.Kind == "" {
			withheld(src)
		}
	}
	if require {
		if err := set.Missing(); err != nil {
			return nil, nil, nil, err
		}
	}
	if !approved {
		return nil, use, set.Monitors, nil
	}
	run := hooks.NewRunner(set, workdir, func(rule, tool string, input json.RawMessage) bool {
		return runtime.HookRuleMatches(rule, tool, input, workdir)
	})
	if flag := taskFlag(task); flag != nil {
		run.Env = flag.Env
	}
	run.Async, run.InUse, run.Session = &e.asyncHooks, &e.usedSkills, owner
	run.Show = showHooks(task)
	if root, err := e.srv.DataDir(); err == nil && owner != "" { // goes with the conversation's folder
		run.EnvDir = filepath.Join(root, "sessions", owner, "env")
	}
	run.Tell = func(event, text string) {
		e.srv.shells.Aside(owner, event, text, event == hooks.SessionStart)
	}
	run.Rewake = func(event, text string) {
		_, printed, _ := strings.Cut(text, "\n")
		e.srv.shells.NotifyWake(owner, text, core.SessionNotice("hook", event, "", printed))
		ctx := context.WithoutCancel(ctx)
		data := map[string]any{"kind": "hook", "name": event, "summary": firstLine(printed, 200), "delivery": "queued"}
		if !sessionBusy(ctx, e.srv.Store, owner) && e.srv.turns.WakeHeld(ctx, owner) {
			data["held"] = true
		}
		e.recordEvent(ctx, task, session, core.Event{Type: "session.notice_delivered", Data: data})
	}
	return run, use, set.Monitors, nil
}

// hookModel finds the model a prompt hook names, as for an agent file: one of
// the conversation's provider that the settings allow.
func (e *Executor) hookModel(task *core.Task, agent *core.Agent, depth int) func(context.Context, string) (string, string) {
	d := e.delegatorFor(task, depth)
	return func(ctx context.Context, name string) (id, problem string) {
		id, _, problem = d.definitionModel(ctx, &agentdefs.Definition{Model: name}, agent.Model, agent.Provider)
		return id, problem
	}
}

// conversation is the session of the conversation that a task works for.
func (e *Executor) conversation(ctx context.Context, task *core.Task, session *core.Session) string {
	id := session.ID
	for up := task; up.ParentTaskID != ""; {
		parent, err := e.srv.Store.GetTask(ctx, up.ParentTaskID)
		if err != nil {
			break
		}
		up, id = parent, parent.SessionID
	}
	return id
}

// Hooks implements api.Extensions.
func (x *extensions) Hooks(_ context.Context, rawDir string) api.HookList {
	if !x.localProjects {
		return api.HookList{Set: hooks.Set{Sources: []hooks.Source{}, Problems: []string{"this server runs no hooks: only the per-user daemon does"}}}
	}
	set := hooks.LoadAll(x.projectDir(rawDir))
	return api.HookList{Set: *set, Pending: set.PendingCount()}
}

func (e *Executor) loadSkillHooks(sessionID string) ([]string, bool) {
	sess, err := e.srv.Store.GetSession(context.Background(), sessionID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) { // one that is being made has none
			slog.Warn("the skills in use", "session_id", sessionID, "err", err)
		}
		return nil, false
	}
	return sess.SkillHooks, true
}

// saveSkillHooks has the keys on disk when it returns: a daemon killed a moment
// later must not come back without a skill's guard.
func (e *Executor) saveSkillHooks(sessionID string, keys []string) {
	if !e.changeSession(context.Background(), sessionID, func(s *core.Session) { s.SkillHooks = keys }) {
		return // logged
	}
	if mem, ok := e.srv.Store.(*store.Memory); ok {
		if err := mem.Save(); err != nil {
			slog.Warn("the skills in use", "session_id", sessionID, "err", err)
		}
	}
}

// resumesWithoutSkills ends the hooks of skills used before the person left a
// conversation that they now resume, also when nothing said that they left: a
// terminal that was killed, or a daemon that was not running. While another
// terminal shows the conversation, nobody has left it.
func (e *Executor) resumesWithoutSkills(task *core.Task, sessionID string) {
	if task.Metadata[SessionStartKey] != runtime.StartResume {
		return
	}
	others := 0
	if e.srv.API != nil {
		for _, id := range e.srv.API.Viewed() {
			if id == sessionID {
				others++
			}
		}
	}
	if task.Metadata[InteractiveKey] == "true" {
		others-- // the terminal that resumes
	}
	if others <= 0 {
		e.usedSkills.End(sessionID)
	}
}
