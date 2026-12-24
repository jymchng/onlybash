package server

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// notTyped are the marks of tasks that a person did not write.
var notTyped = []string{"delegated", "message_from", core.MetaWake, core.MetaSchedule, core.MetaWorkflowRunID}

// typedHere reports whether a person can have written the prompt of task on
// this computer.
//
//go:noinline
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

// fileMentions are the "@file" mentions the person typed in the prompt of
// task, under the conditions of namedFiles. The name of an agent or of an MCP
// server means that, also when a file has it.
func (x *extensions) fileMentions(task *core.Task, agents []agentdefs.Definition, tools []runtime.ExternalTool) []string {
	if task.Metadata[core.MetaFileMentions] == "" || !x.typedHere(task) {
		return nil
	}
	return slices.DeleteFunc(strings.Split(task.Metadata[core.MetaFileMentions], "\n"), func(w string) bool {
		return slices.ContainsFunc(agents, func(d agentdefs.Definition) bool { return d.Name == w }) ||
			slices.ContainsFunc(tools, func(t runtime.ExternalTool) bool { return t.Server == w })
	})
}
