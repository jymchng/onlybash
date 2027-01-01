package server

import (
	"context"
	"log/slog"
	"maps"
	"slices"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// A run of `onlybash -p` in a conversation that is there already has its flags
// and its mode for itself. What it allows does not hold for a turn after it,
// whoever starts that; what it forbids may.

// printRun reports a turn of `onlybash -p`.
func printRun(t *core.Task) bool {
	md := t.Metadata
	return md["await_background_agents"] == "true" && t.ParentTaskID == "" && !daemonTurn(t) && md["message_from"] == "" && md[core.MetaWorkflowRunID] == ""
}

// withoutPrintRuns are a conversation's own turns, oldest first, without such
// runs, but for one that began it: its flags are all that the conversation has.
func withoutPrintRuns(own []*core.Task) []*core.Task {
	if len(own) == 0 {
		return own
	}
	return append([]*core.Task{own[0]}, slices.DeleteFunc(slices.Clone(own[1:]), printRun)...)
}

// standing is t, a turn of a conversation, with the flags that a turn after it
// goes on with. After a run of -p, and after a phase of a workflow, whose client
// may have been one, those are the flags of kept, the turn whose flags the
// conversation keeps, less what t and that run forbid. Otherwise it is t itself.
// run is the newest turn of the person when that was a run of -p. tasks are the
// conversation's turns.
func standing(t *core.Task, tasks []*core.Task) (out, kept, run *core.Task, err error) {
	if t == nil || t.ParentTaskID != "" {
		return t, t, nil, nil
	}
	own := ownTurns(t.SessionID, tasks)
	if kept, _ = keptTurn(t.SessionID, own); kept == nil {
		return t, t, nil, nil
	}
	if run = clientTask(own); run != nil && (!printRun(run) || run.ID == own[0].ID) {
		run = nil
	}
	since := slices.ContainsFunc(own[1:], func(k *core.Task) bool { return printRun(k) && !k.CreatedAt.Before(kept.CreatedAt) })
	if !since && run == nil && t.Metadata[core.MetaWorkflowRunID] == "" {
		return t, t, nil, nil
	}
	k := *t
	k.Execution, k.Metadata = kept.Execution, maps.Clone(kept.Metadata)
	if k.Metadata == nil {
		k.Metadata = map[string]string{}
	}
	for _, less := range []*core.Task{run, t} {
		if less == nil || less.ID == kept.ID {
			continue
		}
		if err := forbidToo(k.Metadata, less.Metadata); err != nil {
			return nil, nil, nil, err
		}
	}
	return &k, kept, run, nil
}

// forbidToo takes from the flags meta what a run did without.
func forbidToo(meta, run map[string]string) error {
	now := maps.Clone(run)
	flag, err := config.AfterARun(meta[flagKey], run[flagKey])
	if err != nil {
		return err
	}
	delete(now, flagKey)
	if flag != "" {
		meta[flagKey] = flag
	}
	for _, k := range []string{runtime.SkipCriticalRmKey, runtime.SkipMountedRmKey} { // it only did not say so
		now[k] = "true"
	}
	if now["strict_mcp_config"] == "true" { // only servers that both name, as the conversation has them
		if now["mcp_config"], err = commonServers(map[string]string{"mcp_config": now["mcp_config"], "strict_mcp_config": "true"}, meta["mcp_config"]); err != nil {
			return err
		}
	}
	return stricter(meta, now)
}

// grantKeys are the flags that allow or add something, for a subagent that goes
// on after the run that started it; for --settings see config.Within.
var grantKeys = []string{"allowed_tools", addDirsKey, "mcp_config", "plugin_dirs", agentsKey, ChannelsKey}

// afterItsRun takes from a subagent's metadata what only the run of -p allowed
// that started it, when that is over. now is what its conversation has.
func (e *Executor) afterItsRun(ctx context.Context, task *core.Task, meta, now map[string]string) error {
	root := task
	for root.ParentTaskID != "" {
		up, err := e.srv.Store.GetTask(ctx, root.ParentTaskID)
		if err != nil {
			break
		}
		root = up
	}
	if !printRun(root) || !root.State.Terminal() {
		return nil
	}
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: root.SessionID, Roots: true})
	if err != nil {
		return err
	}
	if own := ownTurns(root.SessionID, tasks); len(own) == 0 || own[0].ID == root.ID {
		return nil
	}
	for _, k := range grantKeys {
		if meta[k] != now[k] {
			delete(meta, k)
		}
	}
	flag, err := config.Within(meta[flagKey], now[flagKey])
	if meta[flagKey] = flag; flag == "" {
		delete(meta, flagKey)
	}
	return err
}

// newestStanding is the newest turn of a conversation that is not a subagent's,
// with the flags that hold now (standing), for what runs outside a turn.
func (e *Executor) newestStanding(ctx context.Context, sessionID string) *core.Task {
	last := newestTopLevelTask(ctx, e.srv.Store, sessionID)
	if last == nil {
		return nil
	}
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	if err == nil {
		var t *core.Task
		if t, _, _, err = standing(last, tasks); err == nil {
			return t
		}
	}
	slog.Warn("read the flags that a conversation keeps", "session_id", sessionID, "err", err)
	return last
}
