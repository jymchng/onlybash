package server

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// limitsOf holds a subagent's run to what its conversation may do now: a
// person can have gone on with it under stricter flags since the subagent was
// made. A message obeys the flags that its conversation keeps. It is called
// before anything is read from the task's settings.
func (e *Executor) limitsOf(ctx context.Context, task *core.Task, session *core.Session) error {
	var now map[string]string
	err, below := error(nil), false
	switch main := e.conversation(ctx, task, session); {
	case main != session.ID:
		now, err = e.presentFlags(ctx, main)
		below = true
	case task.Metadata[core.MetaAsideOf] != "" && task.Metadata[core.MetaBrowser] != "":
		now, err = e.asideFlags(ctx, task.Metadata[core.MetaAsideOf])
	case !typedByPerson(task) && (session.HasFlags() || task.Metadata["message_from"] != "" || task.Metadata[core.MetaFromProgram] != ""):
		// A message from another computer comes without any flags. A phase of a
		// workflow has those of its start, which can be newer than a prompt.
		now, err = e.flagsKept(ctx, session, task.ID)
	case session.Opened != nil && (!typedByPerson(task) || task.Metadata[core.MetaBrowser] != ""):
		now, err = e.openedFlags(ctx, session, task.ID)
	}
	if err != nil {
		return errs.Errorf("nothing was run: it could not be read what the conversation may do now: %w", err)
	}
	meta := maps.Clone(task.Metadata)
	if meta == nil {
		meta = map[string]string{}
	}
	if below {
		if err := e.afterItsRun(ctx, task, meta, now); err != nil {
			return errs.Errorf("nothing was run: %w", err)
		}
	}
	if err := stricter(meta, now); err != nil {
		return errs.Errorf("nothing was run: %w", err)
	}
	task.Metadata = meta
	return nil
}

// presentFlags are the metadata of the newest prompt of a conversation, or of
// the start of a workflow that runs there since.
func (e *Executor) presentFlags(ctx context.Context, sessionID string) (map[string]string, error) {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	if err != nil {
		return nil, err
	}
	last := clientTask(tasks)
	has, kept := last, last
	if last == nil || !printRun(last) || last.State.Terminal() { // while one runs, its subagents have its flags
		if has, kept, _, err = standing(last, tasks); err != nil {
			return nil, err
		}
	}
	var flags map[string]string
	if has != nil {
		flags = has.Metadata
	}
	if e.srv.workflows != nil {
		for _, run := range e.srv.workflows.List(sessionID) {
			if !run.State.Terminal() && startedSince(run, kept) {
				flags = run.Settings
				break
			}
		}
	}
	s, err := e.srv.Store.GetSession(ctx, sessionID)
	if errors.Is(err, store.ErrNotFound) || err == nil && !openedSince(s, last) {
		return flags, nil
	} else if err != nil {
		return nil, err
	}
	out := maps.Clone(flags)
	if out == nil {
		out = map[string]string{}
	}
	return out, stricter(out, s.Opened.Metadata)
}

// openedFlags are the flags with which a terminal opened the conversation
// after its last prompt; except is a task that does not count.
func (e *Executor) openedFlags(ctx context.Context, session *core.Session, except string) (map[string]string, error) {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: session.ID, Roots: true})
	if err != nil {
		return nil, err
	}
	tasks = slices.DeleteFunc(slices.Clone(tasks), func(t *core.Task) bool { return t.ID == except })
	if !openedSince(session, clientTask(tasks)) {
		return nil, nil
	}
	return session.Opened.Metadata, nil
}

// flagsKept are the flags that session keeps, less what a run of -p since then
// did without: a message or a schedule obeys them. except is a task that does
// not count.
func (e *Executor) flagsKept(ctx context.Context, session *core.Session, except string) (map[string]string, error) {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: session.ID, Roots: true})
	if err != nil {
		return nil, err
	}
	tasks = slices.DeleteFunc(slices.Clone(tasks), func(t *core.Task) bool { return t.ID == except })
	flags, err := KeptFlags(session, tasks)
	if err != nil {
		return nil, err
	}
	_, _, run, err := standing(clientTask(tasks), tasks)
	if err != nil || run == nil {
		return flags, err
	}
	return flags, forbidToo(flags, run.Metadata)
}

// asideFlags are openedFlags for a question beside a conversation: no terminal
// has the copy that answers it open.
func (e *Executor) asideFlags(ctx context.Context, of string) (map[string]string, error) {
	main, err := e.srv.Store.GetSession(ctx, of)
	if errors.Is(err, store.ErrNotFound) || err == nil && main.Opened == nil {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return e.openedFlags(ctx, main, "")
}

// openedSince reports whether a terminal opened s with flags of its own after
// the prompt last.
func openedSince(s *core.Session, last *core.Task) bool {
	return s.Opened != nil && (last == nil || s.Opened.At.After(last.CreatedAt))
}

// asOpened is last, the newest turn of session, for what runs outside a turn: it
// obeys the flags with which a terminal has the conversation open as well.
func (e *Executor) asOpened(ctx context.Context, session *core.Session, last *core.Task) (*core.Task, error) {
	if last == nil || session.Opened == nil {
		return last, nil
	}
	now, err := e.openedFlags(ctx, session, "")
	if err != nil || now == nil {
		return last, err
	}
	t := *last
	if t.Metadata = maps.Clone(last.Metadata); t.Metadata == nil {
		t.Metadata = map[string]string{}
	}
	if err := stricter(t.Metadata, now); err != nil {
		return nil, err
	}
	if restricted(&t) {
		restrictMeta(t.Metadata)
	}
	return &t, nil
}

// openedKeys are the flags that take something away.
var openedKeys = []string{flagKey, "disallowed_tools", "tools", "setting_sources", "strict_mcp_config", "bare", "disable_skills",
	safeModeKey, RequireHooksKey, promptsKey, runtime.RestrictedKey}

// Opened implements api.Extensions. Flags that came before and still hold are
// kept beside the new ones.
func (x *extensions) Opened(ctx context.Context, sessionID string, flags map[string]string) error {
	e := x.exec
	next := map[string]string{}
	for _, k := range openedKeys {
		if v := flags[k]; v != "" {
			next[k] = v
		}
	}
	if len(next) == 0 {
		return nil
	}
	if next["strict_mcp_config"] == "true" && flags["mcp_config"] != "" {
		next["mcp_config"] = flags["mcp_config"]
	}
	s, err := e.srv.Store.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	before, err := e.openedFlags(ctx, s, "")
	if err != nil {
		return err
	}
	if before != nil {
		both := maps.Clone(before)
		if err := stricter(both, next); err != nil {
			return err
		}
		next = both
	}
	if !e.changeSession(ctx, sessionID, func(s *core.Session) { s.Opened = &core.SessionOpened{At: core.Now(), Metadata: next} }) {
		return errs.Errorf("the flags of this conversation could not be saved")
	}
	// What a terminal that is gone left running can be what the flags leave
	// out. The next prompt starts what may run.
	if slices.ContainsFunc([]string{flagKey, "setting_sources", "bare", safeModeKey, runtime.RestrictedKey}, func(k string) bool { return next[k] != "" }) {
		e.unwatch(sessionID)
		e.endMonitors(sessionID, nil)
	}
	return nil
}

// startedSince reports whether run has flags of its own that are newer than
// the prompt last.
func startedSince(run *core.WorkflowRun, last *core.Task) bool {
	return len(run.Settings) > 0 && (last == nil || !last.CreatedAt.After(run.CreatedAt))
}

// stricter takes from a run's metadata what now, that of another turn, does
// not allow. What now allows beyond the run's own is not added.
func stricter(meta, now map[string]string) error {
	flag, err := config.StricterTaskFlag(meta[flagKey], now[flagKey])
	if err != nil {
		return err
	}
	if flag != "" {
		meta[flagKey] = flag
	}
	for _, k := range []string{"disallowed_tools", disallowedFromKey, runtime.AgentToolsKey, sandboxDirsKey} {
		addLines(meta, k, now[k])
	}
	if own, theirs := meta["tools"], now["tools"]; theirs != "" && own != theirs {
		if own != "" {
			theirs = runtime.CommonTools(own, theirs)
		}
		meta["tools"] = theirs
	}
	if own, theirs := meta["setting_sources"], now["setting_sources"]; theirs != "" && own != theirs {
		meta["setting_sources"] = commonSources(own, theirs)
	}
	if now["strict_mcp_config"] == "true" {
		servers, err := commonServers(meta, now["mcp_config"])
		if err != nil {
			return err
		}
		if meta["mcp_config"] = servers; servers == "" {
			delete(meta, "mcp_config")
		}
	}
	for _, k := range []string{"strict_mcp_config", "bare", "disable_skills", safeModeKey, RequireHooksKey, NoSpendingKey, onlyReadsKey, runtime.RestrictedKey} {
		if now[k] == "true" {
			meta[k] = "true"
		}
	}
	if now[promptsKey] == "none" {
		meta[promptsKey] = "none"
	}
	for _, k := range []string{runtime.SkipCriticalRmKey, runtime.SkipMountedRmKey} {
		if now[k] != "true" {
			delete(meta, k)
		}
	}
	return nil
}

func addLines(meta map[string]string, key, lines string) {
	if lines == "" || lines == meta[key] {
		return
	}
	var have []string
	if meta[key] != "" {
		have = strings.Split(meta[key], "\n")
	}
	for _, l := range strings.Split(lines, "\n") {
		if !slices.Contains(have, l) {
			have = append(have, l)
		}
	}
	meta[key] = strings.Join(have, "\n")
}

// commonSources are the settings files that both name; "" names all.
func commonSources(own, now string) string {
	if own == "" {
		return now
	}
	theirs := settingSources(&core.Task{Metadata: map[string]string{"setting_sources": now}})
	mine := settingSources(&core.Task{Metadata: map[string]string{"setting_sources": own}})
	both := slices.DeleteFunc(mine, func(s string) bool { return !slices.Contains(theirs, s) })
	if len(both) == 0 {
		return "none"
	}
	return strings.Join(both, ",")
}

// commonServers are the run's servers of --mcp-config that are the same in
// now; all of now's where it had the configured servers as well.
func commonServers(meta map[string]string, now string) (string, error) {
	own := meta["mcp_config"]
	if own == now || meta["strict_mcp_config"] != "true" {
		return now, nil
	}
	var a, b map[string]mcp.ServerConfig
	for raw, m := range map[string]*map[string]mcp.ServerConfig{own: &a, now: &b} {
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), m); err != nil {
				return "", errs.Errorf("mcp_config: %w", err)
			}
		}
	}
	maps.DeleteFunc(a, func(name string, _ mcp.ServerConfig) bool { _, ok := b[name]; return !ok })
	if len(a) == 0 {
		return "", nil
	}
	for name := range a {
		a[name] = b[name]
	}
	data, err := json.Marshal(a)
	return string(data), err
}
