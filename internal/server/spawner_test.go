package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// spawnHarness is a daemon-like server (local projects on) with a scripted
// provider, plus a running spawner session working in a project folder.
func spawnHarness(t *testing.T, script []model.FakeTurn) (*Server, *model.Fake, *spawner, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	fake := model.NewFake(script)
	cfg := &config.Config{
		APIAddr: "127.0.0.1:0", MachineID: "machine-test", DataDir: t.TempDir(),
		Transport: "memory", LeaseTTL: 30 * time.Second, Executor: "local",
		Provider: "fake", Model: "fake-1",
	}
	srv, err := New(context.Background(), cfg, Options{Version: "test", Provider: fake, LocalProjects: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	project := t.TempDir()
	ctx := context.Background()
	now := core.Now()
	agent := &core.Agent{ID: "agt_spawner", Name: "main", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := srv.Store.CreateAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}
	sess := &core.Session{ID: "ses_spawner", AgentID: agent.ID, Title: "main", MachineID: "machine-test",
		Status: core.SessionRunning, Workspace: project, CreatedAt: now, UpdatedAt: now, Version: 1}
	if err := srv.Store.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	task := &core.Task{ID: "tsk_spawner", AgentID: agent.ID, SessionID: sess.ID, State: core.TaskRunning,
		Input: "main work", Execution: agent.Execution, Metadata: map[string]string{ProjectDirKey: project},
		CreatedAt: now, Version: 1}
	if err := srv.Store.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	return srv, fake, &spawner{exec: srv.executor, task: task, session: sess}, project
}

func TestSpawnSessionStartsBackgroundSession(t *testing.T) {
	srv, fake, sp, project := spawnHarness(t, []model.FakeTurn{{Text: "hello written"}})
	ctx := context.Background()
	res, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "write hello", Name: "demo", Notify: true, ToolCallID: "call_1"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "started" || res.Name != "demo" || res.ProjectDir != project || res.SessionID == "" || res.TaskID == "" {
		t.Fatalf("result: %+v", res)
	}
	sess, err := srv.Store.GetSession(ctx, res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if !sess.Background || sess.Title != "demo" || sess.Workspace != project || sess.AgentID == "agt_spawner" {
		t.Fatalf("session: %+v", sess)
	}
	if sess.SpawnedBy == nil || sess.SpawnedBy.SessionID != "ses_spawner" || sess.SpawnedBy.TaskID != "tsk_spawner" || sess.SpawnedBy.ToolCallID != "call_1" {
		t.Fatalf("spawned_by: %+v", sess.SpawnedBy)
	}
	task := waitTask(t, srv, res.TaskID)
	if task.State != core.TaskCompleted || task.ParentTaskID != "" {
		t.Fatalf("task: %+v", task)
	}
	if task.Metadata[ProjectDirKey] != project || task.Metadata[InteractiveKey] != "true" || task.Metadata[SpawnedBySessionKey] != "ses_spawner" {
		t.Fatalf("metadata: %v", task.Metadata)
	}
	// Its own conversation: the model request carries its own session id.
	if ids := fake.SessionIDs(); len(ids) != 1 || ids[0] != res.SessionID {
		t.Fatalf("model session ids: %v want [%s]", ids, res.SessionID)
	}
	// The spawner hears about it once, and both events are recorded.
	var notes []string
	deadline := time.Now().Add(5 * time.Second)
	for len(notes) == 0 && time.Now().Before(deadline) {
		notes = srv.shells.TakeNotices("ses_spawner")
		time.Sleep(20 * time.Millisecond)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], `Session "demo"`) || !strings.Contains(notes[0], "completed") || !strings.Contains(notes[0], "hello written") {
		t.Fatalf("notice: %v", notes)
	}
	events, _ := srv.Store.ListEvents(ctx, "tsk_spawner", 0, 0)
	kinds := map[string]bool{}
	for _, ev := range events {
		kinds[ev.Type] = true
	}
	if !kinds["session.spawned"] || !kinds["session.notice_delivered"] {
		t.Fatalf("spawner events: %v", kinds)
	}
	// The hub listing by project and by spawner finds it.
	list, err := srv.Store.ListSessions(ctx, store.SessionFilter{SpawnedBy: "ses_spawner"})
	if err != nil || len(list) != 1 || list[0].ID != res.SessionID {
		t.Fatalf("spawned_by filter: %v %v", list, err)
	}
}

func TestSpawnSessionIsIdempotentPerToolCall(t *testing.T) {
	srv, _, sp, _ := spawnHarness(t, []model.FakeTurn{{Text: "ok"}})
	ctx := context.Background()
	first, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "one", ToolCallID: "call_x"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "one", ToolCallID: "call_x"})
	if err != nil {
		t.Fatal(err)
	}
	if !again.Existing || again.SessionID != first.SessionID || again.TaskID != first.TaskID {
		t.Fatalf("retry: %+v first %+v", again, first)
	}
	waitTask(t, srv, first.TaskID)
	if list, _ := srv.Store.ListSessions(ctx, store.SessionFilter{SpawnedBy: "ses_spawner"}); len(list) != 1 {
		t.Fatalf("sessions spawned: %d", len(list))
	}
}

func TestSpawnSessionProjectDir(t *testing.T) {
	_, _, sp, project := spawnHarness(t, nil)
	ctx := context.Background()
	if _, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", ProjectDir: "missing"}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing dir: %v", err)
	}
	file := filepath.Join(project, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", ProjectDir: file}); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("file as dir: %v", err)
	}
	sub := filepath.Join(project, "api")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := sp.resolveDir("api")
	if err != nil || got != sub {
		t.Fatalf("relative: %q %v", got, err)
	}
	home, _ := os.UserHomeDir()
	if got, err := sp.resolveDir("~"); err != nil || got != filepath.Clean(home) {
		t.Fatalf("home: %q %v", got, err)
	}
	if _, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", PermissionMode: "wild"}); err == nil {
		t.Fatal("bad permission mode accepted")
	}
	if _, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Isolation: "vm"}); err == nil {
		t.Fatal("bad isolation accepted")
	}
}

func TestSpawnSessionModelOverrideAndMode(t *testing.T) {
	srv, _, sp, _ := spawnHarness(t, []model.FakeTurn{{Text: "ok"}})
	ctx := context.Background()
	res, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Model: "fake-2", PermissionMode: "plan", Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	task := waitTask(t, srv, res.TaskID)
	ag, err := srv.Store.GetAgent(ctx, task.AgentID)
	if err != nil || ag.Model != "fake-2" || ag.Provider != "fake" {
		t.Fatalf("agent: %+v %v", ag, err)
	}
	if task.Execution.PermissionMode != core.PermPlan || task.Metadata["effort"] != "high" {
		t.Fatalf("task: %+v", task)
	}
}

func TestSpawnNotifyFalseSendsNothing(t *testing.T) {
	srv, _, sp, _ := spawnHarness(t, []model.FakeTurn{{Text: "ok"}})
	res, err := sp.Spawn(context.Background(), runtime.SpawnRequest{Prompt: "p", Notify: false})
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, res.TaskID)
	time.Sleep(100 * time.Millisecond)
	if notes := srv.shells.TakeNotices("ses_spawner"); len(notes) != 0 {
		t.Fatalf("notices: %v", notes)
	}
}

func TestSessionStatusActions(t *testing.T) {
	sleep := `{"command":"sleep 20"}`
	srv, _, sp, _ := spawnHarness(t, []model.FakeTurn{
		{Text: "first done", Usage: model.Usage{InputTokens: 40, OutputTokens: 2}},
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: sleep}}},
	})
	ctx := context.Background()
	a, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "first", Name: "alpha", Notify: true})
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, a.TaskID)
	b, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "second", Name: "beta", Notify: true})
	if err != nil {
		t.Fatal(err)
	}

	st, err := sp.Status(ctx, "alpha")
	if err != nil || st.Status != "idle" || st.LastTaskState != string(core.TaskCompleted) || st.Tokens == 0 {
		t.Fatalf("status alpha: %+v %v", st, err)
	}
	out, err := sp.Output(ctx, a.SessionID, 10)
	if err != nil || out["last_result"] != "first done" {
		t.Fatalf("output: %v %v", out, err)
	}
	if rows, _ := out["entries"].([]map[string]any); len(rows) == 0 {
		t.Fatalf("output entries: %v", out)
	}
	// beta is running its bash command: stop it.
	deadline := time.Now().Add(10 * time.Second)
	for {
		if d, _ := sp.Status(ctx, "beta"); d != nil && d.Status == "running" && srv.executor.Tracked(b.TaskID) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("beta never ran")
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopped, err := sp.Stop(ctx, "be")
	if err != nil || stopped.Status != "stopped" {
		t.Fatalf("stop: %+v %v", stopped, err)
	}
	list, err := sp.List(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "beta" {
		t.Fatalf("list: %+v %v", list, err)
	}

	// A session this conversation did not spawn is out of reach.
	now := core.Now()
	other := &core.Session{ID: "ses_other", AgentID: "agt_spawner", MachineID: "machine-test", Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now, Version: 1,
		SpawnedBy: &core.SpawnOrigin{SessionID: "ses_unrelated", At: now}}
	if err := srv.Store.CreateSession(ctx, other); err != nil {
		t.Fatal(err)
	}
	if _, err := sp.Status(ctx, "ses_other"); err == nil || !strings.Contains(err.Error(), "not started from this conversation") {
		t.Fatalf("foreign session: %v", err)
	}
	if _, err := sp.Stop(ctx, "ses_other"); err == nil {
		t.Fatal("stopped a foreign session")
	}
}

// Card #440: stop ends a session's background commands too, also when its turn
// is over. The model took "end it" for done while the command went on, and the
// session woke up again when that ended.
func TestStopEndsBackgroundCommands(t *testing.T) {
	srv, _, sp, _ := spawnHarness(t, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 60","run_in_background":true}`}}}, {Text: "it runs"}, {Text: "woken"},
	})
	ctx := context.Background()
	a, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "count", Name: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, a.TaskID)
	if n := len(srv.shells.List(a.SessionID)); n != 1 {
		t.Fatalf("%d commands", n)
	}
	st, err := sp.Stop(ctx, "alpha")
	if err != nil || st.StoppedCommands != 1 || st.Status != "stopped" {
		t.Errorf("%+v %v", st, err)
	}
	for _, sh := range srv.shells.List(a.SessionID) {
		if sh.State == runtime.ShellRunning {
			t.Error("the command goes on")
		}
	}
	time.Sleep(200 * time.Millisecond)
	if tasks := sp.topTasks(ctx, a.SessionID); len(tasks) != 1 {
		t.Errorf("the stopped session woke up: %d turns", len(tasks))
	}
	if st, err = sp.Stop(ctx, "alpha"); err != nil || st.StoppedCommands != 0 || st.Status != "idle" {
		t.Errorf("a second stop: %+v %v", st, err)
	}
}

// TestSpawnSessionToolFromATurn drives the tool through a real turn: the
// model calls spawn_session and gets the new session back.
func TestSpawnSessionToolFromATurn(t *testing.T) {
	project := t.TempDir()
	args, _ := json.Marshal(map[string]any{"prompt": "say hi", "name": "demo", "project_dir": project})
	srv, _, _, _ := spawnHarness(t, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "call_spawn", Name: "spawn_session", Arguments: string(args)}}},
		{Text: "done"},
		{Text: "done"},
	})
	ctx := context.Background()
	now := core.Now()
	task := &core.Task{ID: "tsk_turn", AgentID: "agt_spawner", SessionID: "ses_spawner", State: core.TaskAccepted,
		Input: "start a session", Execution: core.DefaultExecutionConfig(), Metadata: map[string]string{ProjectDirKey: project},
		CreatedAt: now, Version: 1}
	if err := srv.Store.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := srv.executor.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, task.ID)
	list, err := srv.Store.ListSessions(ctx, store.SessionFilter{SpawnedBy: "ses_spawner"})
	if err != nil || len(list) != 1 || list[0].Title != "demo" || list[0].SpawnedBy.ToolCallID != "call_spawn" {
		t.Fatalf("spawned: %+v %v", list, err)
	}
	events, _ := srv.Store.ListEvents(ctx, task.ID, 0, 0)
	found := false
	for _, ev := range events {
		if ev.Type == "tool.end" && strings.Contains(toJSON(ev.Data), list[0].ID) && strings.Contains(toJSON(ev.Data), `Started \"demo\"`) {
			found = true
		}
	}
	if !found {
		t.Fatal("spawn_session result does not name the new session")
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// TestSpawnedSessionOutlivesItsSpawner (016 S5): the spawned turn does not
// run under the spawner's context and finishes after the spawner session is deleted (the notice is dropped).
func TestSpawnedSessionOutlivesItsSpawner(t *testing.T) {
	srv, _, sp, _ := spawnHarness(t, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 0.5"}`}}},
		{Text: "still here"},
	})
	ctx, cancel := context.WithCancel(context.Background())
	res, err := sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Notify: true})
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := srv.Store.PurgeSession(context.Background(), "ses_spawner"); err != nil {
		t.Fatal(err)
	}
	task := waitTask(t, srv, res.TaskID)
	if task.State != core.TaskCompleted || task.Result != "still here" {
		t.Fatalf("spawned task: %s %q err=%s", task.State, task.Result, task.Error)
	}
	if notes := srv.shells.TakeNotices("ses_spawner"); len(notes) != 0 {
		t.Fatalf("notice for a deleted spawner: %v", notes)
	}
}
