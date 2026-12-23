package store

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #209: testdata/v0.8.141 is what that version left: two conversations,
// one with a subagent, and a schedule. This version keeps all of it, and what
// it saves is a file v0.8.141 opens again: the same format, no record or field
// gone. A new format number here locks out everybody who goes back.
func TestStateOfAnOldVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("testdata", "v0.8.141"))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "state.json")
	before := readState(t, path)
	m, err := OpenMemoryFileWithSessionLogs(path, filepath.Join(dir, "sessions"), 0)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := m.ListTasks(ctx, TaskFilter{})
	if err != nil || len(tasks) != 3 {
		t.Fatalf("%d tasks, %v", len(tasks), err)
	}
	subagents := 0
	for _, task := range tasks {
		if task.ParentTaskID != "" {
			subagents++
		}
		evs, err := m.ListEvents(ctx, task.ID, 0, 0)
		if err != nil || task.State != core.TaskCompleted || len(evs) == 0 || evs[len(evs)-1].Type != "task.completed" {
			t.Errorf("task %s: %s, %d events, %v", task.ID, task.State, len(evs), err)
		}
	}
	if subagents != 1 {
		t.Errorf("%d subagents", subagents)
	}
	must(t, m.CreateAgent(ctx, testAgent("agt_new"))) // something to save
	must(t, m.Close())

	after := readState(t, path)
	if string(after["version"]) != string(before["version"]) {
		t.Errorf("format %s, was %s", after["version"], before["version"])
	}
	for _, kind := range []string{"agents", "sessions", "tasks", "checkpoints", "schedules"} {
		var was, now []map[string]any
		must(t, json.Unmarshal(before[kind], &was))
		must(t, json.Unmarshal(after[kind], &now))
		id := map[string]string{"agents": "id", "sessions": "session_id", "tasks": "task_id", "checkpoints": "checkpoint_id", "schedules": "id"}[kind]
		found := map[any]map[string]any{}
		for _, r := range now {
			found[r[id]] = r
		}
		if len(was) == 0 {
			t.Errorf("no %s in the old file", kind)
		}
		for _, r := range was {
			for field := range r {
				if _, ok := found[r[id]][field]; !ok {
					t.Errorf("%s %v lost %s", kind, r[id], field)
				}
			}
		}
	}
}

func readState(t *testing.T, path string) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
