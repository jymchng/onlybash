package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #132: a purge takes a task's events from before it had a session out
// of the shared log, and no other task's.
func TestPurgeSessionDropsUnassignedEvents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m, err := OpenMemoryFileWithSessionLogs(filepath.Join(dir, "state.json"), filepath.Join(dir, "sessions"), 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, id := range []string{"a", "b"} {
		task := &core.Task{ID: "tsk_" + id, State: core.TaskAccepted, CreatedAt: core.Now(), Version: 1}
		if err := m.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		if err := m.AppendEvent(ctx, &core.Event{ID: "evt_" + id, TaskID: task.ID, Type: "task.accepted", At: core.Now()}); err != nil {
			t.Fatal(err)
		}
		next := *task
		next.SessionID, next.Version = "ses_"+id, 2
		if err := m.UpdateTask(ctx, &next, 1); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "sessions", unassignedLog, sessionEventsFile)
	if _, err := m.PurgeSession(ctx, "ses_a"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "tsk_a") || !strings.Contains(string(raw), "tsk_b") {
		t.Fatalf("%q %v", raw, err)
	}
	if _, err := m.PurgeSession(ctx, "ses_b"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("the empty log stays: %v", err)
	}
}
