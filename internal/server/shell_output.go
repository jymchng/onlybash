package server

import (
	"encoding/json"
	"log/slog"
	"slices"

	"github.com/jymchng/onlybash/internal/core"
)

// shellOutput are the commands a person ran before the prompt of task. A task
// that a program made has none.
func shellOutput(task *core.Task) (ran []string) {
	raw := task.Metadata[core.MetaShellOutput]
	if raw == "" || task.ParentTaskID != "" || slices.ContainsFunc(notTyped, func(k string) bool { return task.Metadata[k] != "" }) {
		return nil
	}
	if err := json.Unmarshal([]byte(raw), &ran); err != nil {
		slog.Warn("read the output of shell commands", "task_id", task.ID, "err", err)
		return nil
	}
	return ran
}
