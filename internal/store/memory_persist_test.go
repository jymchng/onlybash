package store

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// The per-user daemon's store survives a restart: agents (with provider and
// model), sessions, tasks and events come back; a task cut off mid-run is
// failed with the reason and its session stopped, so it can be resumed.
func TestMemoryFileRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "daemon", "state.json")
	m, err := OpenMemoryFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ag := testAgent("agt_a")
	ag.Provider, ag.Model = "gw", "gpt-6-luna"
	must(t, m.CreateAgent(ctx, ag))
	now := time.Now().UTC()
	must(t, m.CreateSession(ctx, &core.Session{ID: "ses_a", AgentID: "agt_a", Status: core.SessionIdle, CreatedAt: now, UpdatedAt: now}))
	must(t, m.CreateSession(ctx, &core.Session{ID: "ses_b", AgentID: "agt_a", Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now}))
	must(t, m.CreateTask(ctx, &core.Task{ID: "tsk_done", AgentID: "agt_a", SessionID: "ses_a", State: core.TaskCompleted, Input: "remember PELICAN", CreatedAt: now}))
	must(t, m.CreateTask(ctx, &core.Task{ID: "tsk_run", AgentID: "agt_a", SessionID: "ses_b", State: core.TaskRunning, CreatedAt: now}))
	for _, e := range []*core.Event{
		{ID: "e1", TaskID: "tsk_done", Type: "model.delta", Data: map[string]any{"text": "OK"}},
		{ID: "e2", TaskID: "tsk_done", Type: "task.completed"},
		{ID: "e3", TaskID: "tsk_run", Type: "model.delta", Data: map[string]any{"text": "par"}},
	} {
		must(t, m.AppendEvent(ctx, e))
	}
	must(t, m.Close()) // as the daemon does on exit

	r, err := OpenMemoryFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if a, err := r.GetAgent(ctx, "agt_a"); err != nil || a.Provider != "gw" || a.Model != "gpt-6-luna" {
		t.Fatalf("agent: %+v %v", a, err)
	}
	if tk, _ := r.GetTask(ctx, "tsk_done"); tk == nil || tk.State != core.TaskCompleted || tk.Input != "remember PELICAN" {
		t.Fatalf("done task: %+v", tk)
	}
	if tk, _ := r.GetTask(ctx, "tsk_run"); tk == nil || tk.State != core.TaskFailed || !strings.Contains(tk.Error, "daemon stopped") || tk.FinishedAt == nil {
		t.Fatalf("interrupted task: %+v", tk)
	}
	if s, _ := r.GetSession(ctx, "ses_b"); s == nil || s.Status != core.SessionStopped {
		t.Fatalf("interrupted session: %+v", s)
	}
	evs, _ := r.ListEvents(ctx, "tsk_done", 0, 0)
	if len(evs) != 1 || evs[0].Type != "task.completed" {
		t.Fatalf("finished task's deltas should be dropped, got %d events", len(evs))
	}
	if evs, _ := r.ListEvents(ctx, "tsk_run", 0, 0); len(evs) != 1 {
		t.Fatalf("a running task keeps its deltas, got %d", len(evs))
	}
	// New events continue the sequence.
	must(t, r.AppendEvent(ctx, &core.Event{ID: "e4", TaskID: "tsk_done", Type: "note"}))
	if evs, _ := r.ListEvents(ctx, "tsk_done", 0, 0); len(evs) != 2 || evs[1].Seq <= evs[0].Seq {
		t.Fatalf("seq after restore: %+v", evs)
	}
}

// Save writes only when something changed; a store without a file never
// writes.
func TestMemoryFileSavesOnChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.json")
	m, _ := OpenMemoryFile(path)
	must(t, m.Save())
	if _, err := os.Stat(path); err == nil {
		t.Fatal("an unchanged empty store was written")
	}
	must(t, m.CreateAgent(ctx, testAgent("agt_x")))
	must(t, m.Save())
	st1, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st1.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st1.Mode().Perm())
	}
	time.Sleep(10 * time.Millisecond)
	must(t, m.Save())
	if st2, _ := os.Stat(path); !st2.ModTime().Equal(st1.ModTime()) {
		t.Fatal("rewrote an unchanged store")
	}
	if err := NewMemory().Save(); err != nil {
		t.Fatal(err)
	}
}

// A crash right after a prompt was sent must not lose it: a new task does not
// wait for the next regular save.
func TestNewTaskIsSavedSoon(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	path := filepath.Join(t.TempDir(), "state.json")
	m, _ := OpenMemoryFile(path)
	m.StartAutosave(ctx, time.Hour, nil)
	must(t, m.CreateTask(ctx, &core.Task{ID: "tsk_new", State: core.TaskAccepted, Version: 1}))
	for i := 0; ; i++ {
		if b, _ := os.ReadFile(path); strings.Contains(string(b), "tsk_new") {
			return
		}
		if i > 200 {
			t.Fatal("the task was not saved")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A damaged file is moved aside, and the daemon starts empty instead of
// failing.
func TestMemoryFileDamaged(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	os.WriteFile(path, []byte("{not json"), 0o600)
	m, err := OpenMemoryFile(path)
	if m == nil || err == nil || !strings.Contains(err.Error(), "moved to") {
		t.Fatalf("m=%v err=%v", m, err)
	}
	if matches, _ := filepath.Glob(path + ".bad-*"); len(matches) != 1 {
		t.Fatalf("not moved aside: %v", matches)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
