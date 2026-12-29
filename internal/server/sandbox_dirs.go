package server

import (
	"context"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/store"
)

// sandboxDirsKey is task metadata: other folders, one a line, whose /sandbox
// counts for the run as well as its own folder's. They are where the
// conversation was before /cd, and the folder of the session that started it.
const sandboxDirsKey = "sandbox_dirs"

// sandboxDirs are the folders whose /sandbox counts for a task.
func sandboxDirs(task *core.Task) []string {
	var out []string
	if task == nil {
		return nil
	}
	for _, d := range append([]string{settingsDir(task)}, strings.Split(task.Metadata[sandboxDirsKey], "\n")...) {
		if d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// sandboxedDirs are those of dirs a sandbox is chosen for, or may be.
func sandboxedDirs(dirs []string) []string {
	return slices.DeleteFunc(dirs, func(d string) bool {
		c, err := config.SandboxChoice(d)
		return err == nil && c == ""
	})
}

// keepSandboxDirs notes on a task the folders its conversation was in and
// has a sandbox chosen for, whatever the client says: moving on to another
// folder does not lift it.
func (e *Executor) keepSandboxDirs(ctx context.Context, task *core.Task) error {
	if chosen, err := config.SandboxChosen(); err != nil || !chosen || task.SessionID == "" {
		return err
	}
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: task.SessionID, NoTexts: true})
	if err != nil {
		return errs.Errorf("cannot tell whether commands must be sandboxed: %w", err)
	}
	own := sandboxDirs(task)
	var others []string
	for _, t := range tasks {
		for _, d := range sandboxDirs(t) {
			if !slices.Contains(own, d) && !slices.Contains(others, d) {
				others = append(others, d)
			}
		}
	}
	if more := sandboxedDirs(others); len(more) > 0 {
		if had := task.Metadata[sandboxDirsKey]; had != "" {
			more = append([]string{had}, more...)
		}
		if task.Metadata == nil {
			task.Metadata = map[string]string{}
		}
		task.Metadata[sandboxDirsKey] = strings.Join(more, "\n")
	}
	return nil
}
