package store

import (
	"context"
	"errors"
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

// What was deleted is out of the file soon, not with the next regular save: a
// run with --no-session-persistence leaves nothing behind.
func TestDeletedSessionLeavesTheFile(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "state.json")
	m, _ := OpenMemoryFile(path)
	must(t, m.CreateSession(ctx, &core.Session{ID: "ses_a", Version: 1}))
	must(t, m.CreateTask(ctx, &core.Task{ID: "tsk_a", SessionID: "ses_a", Input: "a secret", State: core.TaskCompleted, Version: 1}))
	must(t, m.Save())
	saved := make(chan error, 10)
	m.StartAutosave(ctx, time.Hour, func(err error) { saved <- err })
	if _, err := m.PurgeSession(ctx, "ses_a"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if b, _ := os.ReadFile(path); !strings.Contains(string(b), "a secret") {
			must(t, <-saved)
			must(t, <-saved) // a moment later once more: the folder is not free before
			return
		}
		if time.Now().After(end) {
			t.Fatal("the file still has the prompt")
		}
	}
}

// A damaged file stops the start and stays as it is, until the person sets it
// aside. That works for a damaged file only.
func TestMemoryFileDamaged(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	for _, data := range []string{"{not json", "", `{"version":0}`} {
		must(t, os.WriteFile(path, []byte(data), 0o600))
		m, err := OpenMemoryFile(path)
		if m != nil || !errors.Is(err, ErrDamaged) || !strings.Contains(err.Error(), "`onlybash daemon new-state`") {
			t.Fatalf("%q: m=%v err=%v", data, m != nil, err)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != data {
			t.Fatalf("the file changed: %q %v", b, err)
		}
	}
	aside, err := SetDamagedAside(path)
	if b, rerr := os.ReadFile(aside); err != nil || rerr != nil || string(b) != `{"version":0}` {
		t.Fatalf("set aside: %q %v %v", b, err, rerr)
	}
	if m, err := OpenMemoryFile(path); m == nil || err != nil {
		t.Fatalf("after it: %v", err)
	}
	for _, data := range []string{`{"version":1}`, `{"version":2}`, `{"version":3}`} {
		must(t, os.WriteFile(path, []byte(data), 0o600))
		if _, err := SetDamagedAside(path); err == nil {
			t.Errorf("%s was set aside", data)
		}
		if b, _ := os.ReadFile(path); string(b) != data {
			t.Errorf("%s changed to %q", data, b)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Card #209: a state file that cannot be used as it is stays as it is. One of
// a newer version, whose records this one may not even decode, and one that
// cannot be read right now both stop the start: starting empty would write
// over every conversation.
func TestMemoryFileNotForThisVersion(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	newer := filepath.Join(dir, "newer.json")
	const data = `{"version":3,"saved_at":"2027-01-02T03:04:05Z","sessions":{"ses_a":{}},"tasks":[]}`
	must(t, os.WriteFile(newer, []byte(data), 0o600))
	unreadable := filepath.Join(dir, "unreadable.json") // a folder: reading it fails
	must(t, os.Mkdir(unreadable, 0o700))
	for path, want := range map[string]string{newer: "newer onlybash", unreadable: "unreadable.json"} {
		m, err := OpenMemoryFileWithSessionLogs(path, filepath.Join(dir, "sessions"), 0)
		if m != nil || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: m=%v err=%v", filepath.Base(path), m != nil, err)
		}
	}
	if b, err := os.ReadFile(newer); err != nil || string(b) != data {
		t.Errorf("the newer file changed: %q %v", b, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.bad-*")); len(left) != 0 {
		t.Errorf("moved aside: %v", left)
	}
}

// A state file from before v0.8.133 holds the events itself. When they cannot
// be moved to the per-session logs (a full disk), they stay where they are.
func TestMemoryFileKeepsEventsItCannotMove(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	path, sessions := filepath.Join(dir, "state.json"), filepath.Join(dir, "sessions")
	must(t, os.WriteFile(path, []byte(`{"version":1,"agents":[{"id":"agt_a","version":1}],
 "sessions":[{"session_id":"ses_a","agent_id":"agt_a","status":"IDLE","version":1}],
 "tasks":[{"task_id":"tsk_a","agent_id":"agt_a","session_id":"ses_a","state":"COMPLETED","version":1}],
 "events":[{"event_id":"evt_1","task_id":"tsk_a","seq":1,"type":"task.completed"}],"event_seq":{"tsk_a":1}}`), 0o600))
	must(t, os.WriteFile(sessions, nil, 0o600)) // no folder can be made here
	m, err := OpenMemoryFileWithSessionLogs(path, sessions, 0)
	// Windows takes the file for a folder that is not there yet. Then the
	// events wait in memory, and closing says that they could not be moved.
	waits := err == nil && runtime.GOOS == "windows"
	if err == nil && !waits {
		t.Fatal("no error")
	}
	must(t, m.CreateAgent(ctx, testAgent("agt_b"))) // something to save
	if err := m.Close(); (err != nil) != waits {
		t.Fatalf("close: %v", err)
	}
	must(t, os.Remove(sessions))
	if m, err = OpenMemoryFileWithSessionLogs(path, sessions, 0); err != nil {
		t.Fatal(err)
	}
	if evs, err := m.ListEvents(ctx, "tsk_a", 0, 0); err != nil || len(evs) != 1 {
		t.Fatalf("events %v %v", evs, err)
	}
}
