package server

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

// notTyped are the marks of tasks that a person did not write.
var notTyped = []string{"delegated", "message_from", core.MetaWake, core.MetaSchedule, core.MetaWorkflowRunID}

// typedHere reports whether a person can have written the prompt of task on
// this computer.
func (x *extensions) typedHere(task *core.Task) bool {
	return x != nil && x.localProjects && task.ParentTaskID == "" &&
		!slices.ContainsFunc(notTyped, func(k string) bool { return task.Metadata[k] != "" })
}

// namedFiles are the files the person named in the prompt of task, "" lines
// and relative paths left out. The client's mark is what counts; a task that
// is known to come from elsewhere has none, even if the mark was copied. A
// shared server has none: its callers must not see its files.
func (x *extensions) namedFiles(task *core.Task) []string {
	if !x.typedHere(task) {
		return nil
	}
	var out []string
	for _, p := range strings.Split(task.Metadata[core.MetaNamedFiles], "\n") {
		if filepath.IsAbs(p) && len(out) < core.MaxNamedFiles {
			out = append(out, filepath.Clean(p))
		}
	}
	return out
}
