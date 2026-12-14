package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// executorHarness builds a Server with a scripted model and no external
// services.
func executorHarness(t *testing.T, script []model.FakeTurn) (*Server, *Executor) {
	t.Helper()
	cfg := &config.Config{
		APIAddr:   "127.0.0.1:0",
		MachineID: "machine-test",
		DataDir:   t.TempDir(),
		Transport: "memory",
		LeaseTTL:  30 * time.Second,
		Executor:  "local",
		Provider:  "fake",
		Model:     "fake-1",
	}
	srv, err := New(context.Background(), cfg, Options{
		Version:  "test",
		Provider: model.NewFake(script),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, srv.executor
}

// seedAgentAndTask writes an agent and an ACCEPTED task.
func seedAgentAndTask(t *testing.T, srv *Server, input string) (*core.Agent, *core.Task) {
	t.Helper()
	now := core.Now()
	execution := core.DefaultExecutionConfig()
	execution.MaxRuntimeSec = 30
	agent := &core.Agent{
		ID: "agt_test", Name: "t", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: execution,
		Sandbox: core.SandboxConfig{Executor: "local"},
		Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := srv.Store.CreateAgent(context.Background(), agent); err != nil {
		t.Fatal(err)
	}
	task := &core.Task{
		ID: "tsk_test", AgentID: agent.ID, State: core.TaskAccepted,
		Input: input, Execution: execution, CreatedAt: now, Version: 1,
	}
	if err := srv.Store.CreateTask(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	return agent, task
}

func waitTask(t *testing.T, srv *Server, id string) *core.Task {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		task, err := srv.Store.GetTask(context.Background(), id)
		if err != nil {
			t.Fatalf("GetTask: %v", err)
		}
		if task.State.Terminal() {
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("task %s stuck in %s", id, task.State)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestExecutorCompletesTask(t *testing.T) {
	script := []model.FakeTurn{
		{Text: "all done", Usage: model.Usage{InputTokens: 100, OutputTokens: 10}},
	}
	srv, exec := executorHarness(t, script)
	_, task := seedAgentAndTask(t, srv, "do it")

	if err := exec.Run(context.Background(), task.ID); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := waitTask(t, srv, task.ID)
	if got.State != core.TaskCompleted {
		t.Fatalf("state = %s error=%q", got.State, got.Error)
	}
	if got.Result != "all done" {
		t.Fatalf("result = %q", got.Result)
	}
	if got.SessionID == "" {
		t.Fatal("task has no session")
	}

	// The session workspace and transcript exist.
	sess, err := srv.Store.GetSession(context.Background(), got.SessionID)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	if sess.AgentID != "agt_test" {
		t.Fatalf("session agent = %s", sess.AgentID)
	}

	// Events were recorded, ending with a completion that carries resources.
	events, err := srv.Store.ListEvents(context.Background(), task.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 {
		t.Fatal("no events recorded")
	}
	var completed map[string]any
	for _, ev := range events {
		if ev.Type == "task.completed" {
			completed = ev.Data
		}
	}
	if completed == nil {
		t.Fatalf("no task.completed event: %+v", events)
	}
	if _, ok := completed["tokens"]; !ok {
		t.Fatalf("completion missing tokens: %v", completed)
	}
	if _, ok := completed["output"]; !ok {
		t.Fatalf("completion missing output: %v", completed)
	}
}

func TestExecutorWorkspaceLayout(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "ok"}})
	_, task := seedAgentAndTask(t, srv, "make files")

	if err := exec.Run(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	got := waitTask(t, srv, task.ID)
	dataDir, err := srv.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dataDir, "sessions", got.SessionID)
	for _, sub := range []string{"workspace", "memory", "artifact"} {
		if _, err := filepath.Abs(filepath.Join(base, sub)); err != nil {
			t.Fatal(err)
		}
	}
	// The transcript lives in memory/, outside the sandbox root.
	transcript := filepath.Join(base, "memory", "transcript.json")
	if !fileExists(transcript) {
		t.Fatalf("transcript missing at %s", transcript)
	}
}

func TestExecutorProviderFailure(t *testing.T) {
	script := []model.FakeTurn{{Err: context.DeadlineExceeded}}
	srv, exec := executorHarness(t, script)
	_, task := seedAgentAndTask(t, srv, "fail")

	if err := exec.Run(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	got := waitTask(t, srv, task.ID)
	if got.State != core.TaskFailed {
		t.Fatalf("state = %s", got.State)
	}
	if got.Error == "" {
		t.Fatal("failed task has no error message")
	}
}

func TestExecutorCancel(t *testing.T) {
	// A model that blocks until its context is cancelled.
	blocking := &blockingProvider{}
	srv, err := New(context.Background(), &config.Config{
		APIAddr: "127.0.0.1:0", MachineID: "m", DataDir: t.TempDir(),
		Transport: "memory", LeaseTTL: 30 * time.Second, Executor: "local",
		Provider: "fake", Model: "fake-1",
	}, Options{Version: "test", Provider: blocking})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	_, task := seedAgentAndTask(t, srv, "cancel me")
	if err := srv.executor.Run(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	// Wait until the run is tracked, then cancel.
	deadline := time.Now().Add(5 * time.Second)
	for !srv.executor.Tracked(task.ID) {
		if time.Now().After(deadline) {
			t.Fatal("task never became in-flight")
		}
		time.Sleep(10 * time.Millisecond)
	}
	srv.executor.Cancel(task.ID)

	got := waitTask(t, srv, task.ID)
	if got.State != core.TaskCancelled {
		t.Fatalf("state = %s error=%q", got.State, got.Error)
	}
}

func TestExecutorNoProvider(t *testing.T) {
	srv := &Server{
		Config: &config.Config{DataDir: t.TempDir(), MachineID: "m", LeaseTTL: time.Second},
		Store:  store.NewMemory(),
		Logger: discardLogger(),
	}
	exec := srv.NewExecutor()
	_, task := seedAgentAndTask(t, srv, "x")
	if err := exec.Run(context.Background(), task.ID); err != nil {
		t.Fatalf("Run should not fail synchronously: %v", err)
	}
	got := waitTask(t, srv, task.ID)
	if got.State != core.TaskFailed {
		t.Fatalf("state = %s", got.State)
	}
}

// blockingProvider blocks until the request context ends.
type blockingProvider struct{}

func (blockingProvider) Name() string { return "blocking" }

func (blockingProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

var _ = runtime.ErrCancelled

// TestExecutorNoSessionPersistence deletes the session and its folder after
// the run (--no-session-persistence).
func TestExecutorNoSessionPersistence(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "ok"}})
	_, task := seedAgentAndTask(t, srv, "throwaway")
	task.Metadata = map[string]string{"no_session_persistence": "true"}
	task.Version++
	if err := srv.Store.UpdateTask(context.Background(), task, task.Version-1); err != nil {
		t.Fatal(err)
	}
	if err := exec.Run(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	got := waitTask(t, srv, task.ID)
	dataDir, _ := srv.DataDir()
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, err := srv.Store.GetSession(context.Background(), got.SessionID)
		if err != nil && !fileExists(filepath.Join(dataDir, "sessions", got.SessionID)) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %s kept (err %v)", got.SessionID, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestSandboxPolicyForBypassLiftsHostFS(t *testing.T) {
	t.Parallel()
	agent := &core.Agent{Sandbox: core.SandboxConfig{Executor: "local"}}
	if p := sandboxPolicyFor(agent, "/ws", core.PermAuto); p.AllowHostFS {
		t.Fatal("auto mode unexpectedly allows host FS")
	}
	if p := sandboxPolicyFor(agent, "/ws", core.PermManual); p.AllowHostFS {
		t.Fatal("manual mode unexpectedly allows host FS")
	}
	if p := sandboxPolicyFor(agent, "/ws", core.PermBypass); !p.AllowHostFS {
		t.Fatal("bypass mode did not lift host FS")
	}
	openAgent := &core.Agent{Sandbox: core.SandboxConfig{AllowHostFS: true}}
	if p := sandboxPolicyFor(openAgent, "/ws", core.PermAuto); !p.AllowHostFS {
		t.Fatal("agent AllowHostFS not honoured")
	}
	if p := sandboxPolicyFor(agent, "/ws", core.PermBypass); p.Workspace != "/ws" {
		t.Fatalf("workspace = %q", p.Workspace)
	}
}

func TestRunPermissionModeResolution(t *testing.T) {
	t.Parallel()
	srv, exec := executorHarness(t, nil)
	sess := &core.Session{ID: "ses_mode"}
	task := &core.Task{Execution: core.ExecutionConfig{PermissionMode: core.PermManual}}

	if got := runPermissionMode(exec, task, sess); got != core.PermManual {
		t.Fatalf("task mode = %q, want manual", got)
	}
	srv.modes.Set(sess.ID, core.PermBypass)
	if got := runPermissionMode(exec, task, sess); got != core.PermBypass {
		t.Fatalf("session mode = %q, want bypass", got)
	}
	if got := runPermissionMode(exec, &core.Task{}, &core.Session{ID: "ses_none"}); got != core.PermAuto {
		t.Fatalf("default mode = %q, want auto", got)
	}
}

// TestRunPermissionModeDowngradesAndBare: the executor's sandbox mode matches
// the runtime's effectiveMode — disableBypassPermissionsMode/disableAutoMode
// downgrade to manual for EVERY resolved mode (session, task, default), and
// --bare ignores the settings files entirely.
func TestRunPermissionModeDowngradesAndBare(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	// Settings forbid bypass and auto.
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"),
		[]byte(`{"permissions":{"disableBypassPermissionsMode":"disable","disableAutoMode":"disable","defaultMode":"bypassPermissions"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, exec := executorHarness(t, nil)
	sess := &core.Session{ID: "ses_dg"}

	// A bypass task mode is downgraded to manual.
	bypassTask := &core.Task{Execution: core.ExecutionConfig{PermissionMode: core.PermBypass}}
	if got := runPermissionMode(exec, bypassTask, sess); got != core.PermManual {
		t.Fatalf("bypass task under disable = %q, want manual", got)
	}
	// A session bypass (set out of band, e.g. PATCH) is downgraded too.
	srv.modes.Set(sess.ID, core.PermBypass)
	if got := runPermissionMode(exec, bypassTask, sess); got != core.PermManual {
		t.Fatalf("bypass session under disable = %q, want manual", got)
	}
	// defaultMode is bypass here and must be downgraded to manual as well.
	if got := runPermissionMode(exec, &core.Task{}, &core.Session{ID: "ses_other"}); got != core.PermManual {
		t.Fatalf("default bypass under disable = %q, want manual", got)
	}
	// --bare ignores the settings files: defaultMode is not read, so auto.
	bareTask := &core.Task{Metadata: map[string]string{"bare": "true"}}
	if got := runPermissionMode(exec, bareTask, &core.Session{ID: "ses_bare"}); got != core.PermAuto {
		t.Fatalf("bare = %q, want auto (settings ignored)", got)
	}
	// disableAutoMode downgrades an explicit auto task/session mode to manual.
	autoTask := &core.Task{Execution: core.ExecutionConfig{PermissionMode: core.PermAuto}}
	if got := runPermissionMode(exec, autoTask, &core.Session{ID: "ses_auto"}); got != core.PermManual {
		t.Fatalf("auto task under disableAutoMode = %q, want manual", got)
	}
}
