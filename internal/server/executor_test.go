package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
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
	// The state is saved first, then the event.
	eventually(t, "the completion event", func() bool { return len(taskEvents(t, srv, task.ID, "task.completed")) > 0 })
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

// TestExecutorEventNotificationCarriesSequence (S30-5): the change
// notification for a stored event carries the sequence the store assigned.
func TestExecutorEventNotificationCarriesSequence(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "hello"}})
	var mu sync.Mutex
	var notes []api.Notification
	exec.onChange = func(n api.Notification) {
		if n.Seq == 0 {
			return
		}
		mu.Lock()
		notes = append(notes, n)
		mu.Unlock()
	}
	_, task := seedAgentAndTask(t, srv, "say hi")
	if err := exec.Run(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, task.ID)

	// waitTask returns on the state change; the completion event follows it.
	var completed *core.Event
	deadline := time.Now().Add(10 * time.Second)
	for completed == nil && time.Now().Before(deadline) {
		evs, _ := srv.Store.ListEvents(context.Background(), task.ID, 0, 0)
		for _, ev := range evs {
			if ev.Type == "task.completed" {
				completed = ev
			}
		}
		if completed == nil {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if completed == nil {
		t.Fatal("no task.completed event")
	}

	// The notification is published after the append; wait for it.
	deadline = time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		found := false
		for _, n := range notes {
			if n.TaskID == task.ID && n.Seq == completed.Seq {
				found = true
			}
		}
		mu.Unlock()
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no notification for %s seq %d", task.ID, completed.Seq)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Every notified sequence belongs to a stored event.
	evs, _ := srv.Store.ListEvents(context.Background(), task.ID, 0, 0)
	bySeq := make(map[int64]*core.Event, len(evs))
	for _, ev := range evs {
		bySeq[ev.Seq] = ev
	}
	mu.Lock()
	defer mu.Unlock()
	for _, n := range notes {
		if ev := bySeq[n.Seq]; ev == nil || ev.TaskID != n.TaskID {
			t.Fatalf("notification %s/%d has no stored event", n.TaskID, n.Seq)
		}
	}
}

// TestExecutorBatchesStreamFrames: the executor's events go through the
// batched writer, so a long streamed answer costs far fewer store calls than
// events.
func TestExecutorBatchesStreamFrames(t *testing.T) {
	fake := model.NewFake([]model.FakeTurn{
		{Text: strings.Repeat("x", 96*100), Usage: model.Usage{InputTokens: 10, OutputTokens: 5}},
	})
	fake.StreamChunk = 1 // one model.delta per 96 bytes
	cfg := &config.Config{
		APIAddr: "127.0.0.1:0", MachineID: "machine-test", DataDir: t.TempDir(),
		Transport: "memory", LeaseTTL: 30 * time.Second, Executor: "local",
		Provider: "fake", Model: "fake-1",
	}
	srv, err := New(context.Background(), cfg, Options{Version: "test", Provider: fake})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	mem, ok := srv.Store.(*store.Memory)
	if !ok {
		t.Fatalf("store = %T, want *store.Memory", srv.Store)
	}
	counting := &countingBatchStore{Memory: mem}
	srv.Store = counting

	_, task := seedAgentAndTask(t, srv, "stream a lot")
	if err := srv.executor.Run(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, task.ID)

	// The completion event is durable and written after the state; once it is
	// stored, every delta before it is too.
	deadline := time.Now().Add(10 * time.Second)
	for {
		evs, _ := srv.Store.ListEvents(context.Background(), task.ID, 0, 0)
		done := false
		for _, ev := range evs {
			if ev.Type == "task.completed" {
				done = true
			}
		}
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("task.completed never stored")
		}
		time.Sleep(10 * time.Millisecond)
	}
	calls, events := counting.counts()
	if events < 100 {
		t.Fatalf("events = %d, want the streamed answer's deltas", events)
	}
	if calls >= events/2 {
		t.Fatalf("%d AppendEvents calls for %d events: not batched", calls, events)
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

// A session with an earlier turn is not the run's own: an older client that
// resumes one with --no-session-persistence must not lose it.
func TestExecutorNoSessionPersistenceKeepsEarlierSession(t *testing.T) {
	srv, exec := executorHarness(t, []model.FakeTurn{{Text: "one"}, {Text: "two"}})
	ctx := context.Background()
	_, first := seedAgentAndTask(t, srv, "first")
	if err := exec.Run(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	sid := waitTask(t, srv, first.ID).SessionID
	second := *first
	second.ID, second.SessionID, second.Version, second.State = "tsk_second", sid, 1, core.TaskAccepted
	second.Metadata = map[string]string{"no_session_persistence": "true"}
	if err := srv.Store.CreateTask(ctx, &second); err != nil {
		t.Fatal(err)
	}
	if err := exec.Run(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, second.ID)
	time.Sleep(300 * time.Millisecond) // the deletion would follow the end
	dataDir, _ := srv.DataDir()
	if _, err := srv.Store.GetSession(ctx, sid); err != nil || !fileExists(filepath.Join(dataDir, "sessions", sid)) {
		t.Fatalf("the earlier session was deleted: %v", err)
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

// S56-4: /compact and a goal check report what they cost; without a price
// the field is absent.
func TestCallsOutsideARunReportCost(t *testing.T) {
	const summary = "<summary>so far</summary>"
	for _, priced := range []bool{true, false} {
		usage := model.Usage{InputTokens: 1_000_000, OutputTokens: 500_000}
		srv, exec := executorHarness(t, []model.FakeTurn{
			{Text: "all done"},
			{Text: `{"met":false,"reason":"no","cost_usd":7}`, Usage: usage},
			{Text: summary, Usage: usage},
		})
		if priced {
			home := t.TempDir()
			t.Setenv("ONLYBASH_HOME", home)
			if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"modelPricing":{"fake-1":{"input":2,"output":4}}}`), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Provider, cfg.Model, cfg.Executor, cfg.DataDir = "fake", "fake-1", "local", srv.Config.DataDir
			srv.Config = cfg
			srv.providers = newProviderSet(srv)
		}
		_, task := seedAgentAndTask(t, srv, strings.Repeat("do it ", 200)) // more than its summary
		if err := exec.Run(context.Background(), task.ID); err != nil {
			t.Fatal(err)
		}
		sid := waitTask(t, srv, task.ID).SessionID
		check, err := exec.CheckGoal(context.Background(), sid, "it works")
		if err != nil {
			t.Fatal(err)
		}
		res, err := exec.CompactSession(context.Background(), sid, &api.CompactRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if check.Tokens != 1_500_000 || res.Tokens != 1_500_000 {
			t.Errorf("tokens %d and %d", check.Tokens, res.Tokens)
		}
		for name, v := range map[string]struct {
			body any
			cost *float64
		}{"goal": {check, check.CostUSD}, "compact": {res, res.CostUSD}} {
			b, _ := json.Marshal(v.body)
			if has := strings.Contains(string(b), "cost_usd"); has != priced || priced && *v.cost != 4 {
				t.Errorf("%s, priced %v: %s", name, priced, b)
			}
		}
	}
}

// S62-10: a forgotten session leaves no shell behind, and stops no other
// session's.
func TestForgetSessionKillsItsShells(t *testing.T) {
	background := model.FakeTurn{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 60","run_in_background":true}`}}}
	srv, exec := executorHarness(t, []model.FakeTurn{background, {Text: "ok"}, background, {Text: "ok"}})
	ctx := context.Background()
	_, kept := seedAgentAndTask(t, srv, "keep")
	run := func(id string) runtime.ShellInfo {
		t.Helper()
		if err := exec.Run(ctx, id); err != nil {
			t.Fatal(err)
		}
		got := waitTask(t, srv, id)
		shells := srv.shells.List(got.SessionID)
		if got.State != core.TaskCompleted || len(shells) != 1 {
			t.Fatalf("%s %s: shells %+v", got.State, got.Error, shells)
		}
		return shells[0]
	}
	other := run(kept.ID)
	forgotten := *kept
	forgotten.ID, forgotten.SessionID, forgotten.Version = "tsk_forget", "", 1
	forgotten.State = core.TaskAccepted
	forgotten.Metadata = map[string]string{"no_session_persistence": "true"}
	if err := srv.Store.CreateTask(ctx, &forgotten); err != nil {
		t.Fatal(err)
	}
	mine := run(forgotten.ID)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if sh, _ := srv.shells.Get(mine.ID); sh.State == runtime.ShellKilled {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("the forgotten session's shell is %s", sh.State)
		}
	}
	if sh, _ := srv.shells.Get(other.ID); sh.State != runtime.ShellRunning {
		t.Fatalf("another session's shell is %s", sh.State)
	}
}
