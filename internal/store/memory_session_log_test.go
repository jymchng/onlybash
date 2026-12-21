package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// setupSessionLogStore opens a file-backed Memory with per-session logs and
// one agent, session and task.
func setupSessionLogStore(t *testing.T, deltaBytes int) (context.Context, *Memory, string, string, string) {
	t.Helper()
	ctx := context.Background()
	base := t.TempDir()
	path := filepath.Join(base, "daemon", "state.json")
	sessions := filepath.Join(base, "sessions")
	m, err := OpenMemoryFileWithSessionLogs(path, sessions, deltaBytes)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	must(t, m.CreateAgent(ctx, testAgent("agt_a")))
	must(t, m.CreateSession(ctx, &core.Session{ID: "ses_a", AgentID: "agt_a", Status: core.SessionIdle, CreatedAt: now, UpdatedAt: now}))
	must(t, m.CreateTask(ctx, &core.Task{ID: "tsk_1", AgentID: "agt_a", SessionID: "ses_a", State: core.TaskRunning, CreatedAt: now}))
	return ctx, m, path, sessions, filepath.Join(sessions, "ses_a", sessionEventsFile)
}

// Events in the old snapshot are migrated into the per-session file; the
// snapshot then stops carrying them and a reopen does not duplicate them.
func TestMemorySessionLogsMigrateAndPersist(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	base := t.TempDir()
	path := filepath.Join(base, "daemon", "state.json")
	sessions := filepath.Join(base, "sessions")
	m, err := OpenMemoryFile(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	must(t, m.CreateAgent(ctx, testAgent("agt_a")))
	must(t, m.CreateSession(ctx, &core.Session{ID: "ses_a", AgentID: "agt_a", Status: core.SessionIdle, CreatedAt: now, UpdatedAt: now}))
	must(t, m.CreateTask(ctx, &core.Task{ID: "tsk_1", AgentID: "agt_a", SessionID: "ses_a", State: core.TaskRunning, CreatedAt: now}))
	for _, e := range []*core.Event{
		{ID: "e1", TaskID: "tsk_1", Type: "user.message"},
		{ID: "e2", TaskID: "tsk_1", Type: "model.delta"},
		{ID: "e3", TaskID: "tsk_1", Type: "task.completed"},
	} {
		must(t, m.AppendEvent(ctx, e))
	}
	must(t, m.Save())

	r, err := OpenMemoryFileWithSessionLogs(path, sessions, 1024)
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(sessions, "ses_a", sessionEventsFile)
	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("session log not written: %v", err)
	}
	evs, _ := r.ListEvents(ctx, "tsk_1", 0, 0)
	if len(evs) != 3 {
		t.Fatalf("events after migration: %d", len(evs))
	}
	must(t, r.Save())
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"events":[]`) {
		t.Fatalf("state.json still carries events: %s", string(data)[:200])
	}
	again, err := OpenMemoryFileWithSessionLogs(path, sessions, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if evs, _ := again.ListEvents(ctx, "tsk_1", 0, 0); len(evs) != 3 {
		t.Fatalf("duplicated or lost on reopen: %d", len(evs))
	}
}

// A long streamed answer keeps a bounded tail of frames in memory and on
// disk; record events survive, and a restart keeps the same window.
func TestMemorySessionLogsBoundStreamFrames(t *testing.T) {
	t.Parallel()
	ctx, m, path, sessions, logPath := setupSessionLogStore(t, 256)
	countFrames := func(evs []*core.Event) (frames int, newest int64, completed bool) {
		for _, e := range evs {
			if core.EventIsStreamFrame(e) {
				frames++
				if e.Seq > newest {
					newest = e.Seq
				}
			}
			if e.Type == "task.completed" {
				completed = true
			}
		}
		return
	}
	for i := 0; i < 100; i++ {
		must(t, m.AppendEvent(ctx, &core.Event{TaskID: "tsk_1", Type: "model.delta", Data: map[string]any{"text": strings.Repeat("x", 32)}}))
	}
	must(t, m.AppendEvent(ctx, &core.Event{TaskID: "tsk_1", Type: "task.completed"}))
	evs, _ := m.ListEvents(ctx, "tsk_1", 0, 0)
	frames, newest, completed := countFrames(evs)
	if !completed || newest != 100 || frames == 0 || frames >= 100 {
		t.Fatalf("live window: frames %d newest %d completed %v", frames, newest, completed)
	}
	must(t, m.Save())
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 2048 {
		t.Fatalf("session log grew to %d bytes", info.Size())
	}
	r, err := OpenMemoryFileWithSessionLogs(path, sessions, 256)
	if err != nil {
		t.Fatal(err)
	}
	evs, _ = r.ListEvents(ctx, "tsk_1", 0, 0)
	frames2, newest2, completed2 := countFrames(evs)
	if !completed2 || newest2 != 100 || frames2 == 0 || frames2 >= 100 {
		t.Fatalf("after restart: frames %d newest %d completed %v", frames2, newest2, completed2)
	}
}

// A cursor below the retained window is told once with events.gap.
func TestMemorySessionLogsGap(t *testing.T) {
	t.Parallel()
	ctx, m, _, _, _ := setupSessionLogStore(t, 128)
	for i := 0; i < 40; i++ {
		must(t, m.AppendEvent(ctx, &core.Event{TaskID: "tsk_1", Type: "model.delta", Data: map[string]any{"text": strings.Repeat("y", 32)}}))
	}
	evs, _ := m.ListEvents(ctx, "tsk_1", 0, 0)
	if len(evs) == 0 || evs[0].Type != "events.gap" {
		t.Fatalf("no gap first: %+v", evs)
	}
	oldest, _ := evs[0].Data["oldest_seq"].(int64)
	if oldest == 0 {
		if f, ok := evs[0].Data["oldest_seq"].(float64); ok {
			oldest = int64(f)
		}
	}
	if oldest <= 1 || evs[0].Data["requested_after"] != int64(0) {
		t.Fatalf("gap data: %+v", evs[0].Data)
	}
	after, _ := m.ListEvents(ctx, "tsk_1", oldest, 0)
	if len(after) > 0 && after[0].Type == "events.gap" {
		t.Fatalf("gap again after the window: %+v", after[0])
	}
}

// Purging a session removes its log, so a restart does not resurrect it.
func TestMemorySessionLogsPurge(t *testing.T) {
	t.Parallel()
	ctx, m, path, sessions, logPath := setupSessionLogStore(t, 1024)
	must(t, m.AppendEvent(ctx, &core.Event{TaskID: "tsk_1", Type: "user.message"}))
	must(t, m.Save())
	if _, err := os.Stat(logPath); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PurgeSession(ctx, "ses_a"); err != nil {
		t.Fatal(err)
	}
	must(t, m.Save())
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("log survived purge: %v", err)
	}
	r, err := OpenMemoryFileWithSessionLogs(path, sessions, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if evs, _ := r.ListEvents(ctx, "tsk_1", 0, 0); len(evs) != 0 {
		t.Fatalf("events resurrected: %d", len(evs))
	}
}
