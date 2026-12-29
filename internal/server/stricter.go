package server

import (
	"context"
	"encoding/json"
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
// made. It is called before anything is read from the task's settings.
func (e *Executor) limitsOf(ctx context.Context, task *core.Task, session *core.Session) error {
	if task.ParentTaskID == "" {
		return nil
	}
	main := e.conversation(ctx, task, session)
	if main == session.ID {
		return nil
	}
	now, err := e.presentFlags(ctx, main)
	if err != nil {
		return errs.Errorf("nothing was run: it could not be read what the conversation may do now: %w", err)
	}
	meta := maps.Clone(task.Metadata)
	if meta == nil {
		meta = map[string]string{}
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
	if e.srv.workflows != nil {
		for _, run := range e.srv.workflows.List(sessionID) {
			if !run.State.Terminal() && startedSince(run, last) {
				return run.Settings, nil
			}
		}
	}
	if last == nil {
		return nil, nil
	}
	return last.Metadata, nil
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
