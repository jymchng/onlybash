package server

import (
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

// notTyped are the marks of tasks that a person did not write.
var notTyped = []string{"delegated", "message_from", core.MetaWake, core.MetaSchedule, core.MetaWorkflowRunID}

// namedFiles are the files the person named in the prompt of task, "" lines
// and relative paths left out. The client's mark is what counts; a task that
// is known to come from elsewhere has none, even if the mark was copied. A
// shared server has none: its callers must not see its files.
func (x *extensions) namedFiles(task *core.Task) []string {
	if x == nil || !x.localProjects || task.ParentTaskID != "" {
		return nil
	}
	for _, k := range notTyped {
		if task.Metadata[k] != "" {
			return nil
		}
	}
	var out []string
	for _, p := range strings.Split(task.Metadata[core.MetaNamedFiles], "\n") {
		if filepath.IsAbs(p) && len(out) < core.MaxNamedFiles {
			out = append(out, filepath.Clean(p))
		}
	}
	return out
}
