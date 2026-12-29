package server

import (
	"context"
	"path/filepath"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// past is runtime.Config.Past for a turn that the person typed on this
// computer, else nil: the conversations of all projects are not for a command
// that the agent runs, for another session or for a subagent.
func (e *Executor) past(task *core.Task) func(context.Context, bool, time.Time) ([]runtime.Past, error) {
	md := task.Metadata
	if e.srv.ext == nil || !e.srv.ext.localProjects || task.ParentTaskID != "" || daemonTurn(task) ||
		md[core.MetaFromProgram] != "" || md["message_from"] != "" || md[core.MetaWorkflowRunID] != "" {
		return nil
	}
	return func(ctx context.Context, everywhere bool, since time.Time) ([]runtime.Past, error) {
		f := store.TaskFilter{Resumable: true, LatestPerSession: true, Descending: true}
		if !everywhere {
			if f.ProjectDir = settingsDir(task); f.ProjectDir == "" {
				return nil, nil
			}
		}
		list, err := e.srv.Store.ListTasks(ctx, f)
		if err != nil {
			return nil, err
		}
		var out []runtime.Past
		for _, t := range list {
			if t.CreatedAt.Before(since) {
				break // the newest are first
			}
			if dir := e.srv.sessionFolder(t.SessionID); dir != "" {
				out = append(out, runtime.Past{Path: filepath.Join(dir, "memory", "transcript.json"), Project: t.Metadata[ProjectDirKey]})
			}
		}
		return out, nil
	}
}
