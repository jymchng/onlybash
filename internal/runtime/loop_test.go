package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/steadytest"
)

// fakeProvider replays scripted turns in order.
type fakeProvider struct {
	mu       sync.Mutex
	turns    []*model.Response
	err      error
	requests []model.Request
	// onCall, when set, runs as call n (from 0) is answered.
	onCall func(n int)
}

func (f *fakeProvider) Name() string { return "fake" }

func (f *fakeProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	err := f.err
	if len(f.turns) == 0 {
		f.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("fake: script exhausted")
	}
	resp := f.turns[0]
	f.turns = f.turns[1:]
	n, hook := len(f.requests)-1, f.onCall
	f.mu.Unlock()
	if hook != nil {
		hook(n)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// fakeExecutor records requests and returns a scripted result per call.
type fakeExecutor struct {
	mu       sync.Mutex
	requests []sandbox.ExecRequest
	results  []*sandbox.ExecResult
	err      error
}

func (f *fakeExecutor) Name() string { return "fake" }

func (f *fakeExecutor) Exec(ctx context.Context, req sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	var res *sandbox.ExecResult
	if len(f.results) > 0 {
		res = f.results[0]
		f.results = f.results[1:]
	}
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if res == nil {
		res = &sandbox.ExecResult{}
	}
	return res, nil
}

func (f *fakeExecutor) WriteFile(ctx context.Context, relPath string, data []byte) error {
	return nil
}

func (f *fakeExecutor) ReadFile(ctx context.Context, relPath string) ([]byte, error) {
	return nil, os.ErrNotExist
}

func (f *fakeExecutor) Close() error { return nil }

func (f *fakeExecutor) lastRequest(t *testing.T) sandbox.ExecRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("executor received no requests")
	}
	return f.requests[len(f.requests)-1]
}

// checkpointStore is an in-memory CheckpointStore.
type checkpointStore struct {
	mu    sync.Mutex
	saved []*core.Checkpoint
}

func (c *checkpointStore) Save(ctx context.Context, cp *core.Checkpoint) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.saved = append(c.saved, cp)
	return nil
}

func (c *checkpointStore) Latest(ctx context.Context, sessionID string) (*core.Checkpoint, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.saved) - 1; i >= 0; i-- {
		if c.saved[i].SessionID == sessionID {
			return c.saved[i], nil
		}
	}
	return nil, errors.New("no checkpoint")
}

func (c *checkpointStore) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.saved)
}

func (c *checkpointStore) last() *core.Checkpoint {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.saved) == 0 {
		return nil
	}
	return c.saved[len(c.saved)-1]
}

func textTurn(text string, usage model.Usage) *model.Response {
	return &model.Response{
		Message: model.Message{Role: model.RoleAssistant, Content: text},
		Usage:   usage,
	}
}

func toolTurn(calls ...model.ToolCall) *model.Response {
	return &model.Response{
		Message: model.Message{Role: model.RoleAssistant, ToolCalls: calls},
		Usage:   model.Usage{InputTokens: 100, OutputTokens: 20},
	}
}

func call(id, name string, args any) model.ToolCall {
	raw, _ := json.Marshal(args)
	return model.ToolCall{ID: id, Name: name, Arguments: string(raw)}
}

// testRun wires the per-test collaborators.
type testRun struct {
	engine  *runtime.EngineImpl
	cfg     runtime.Config
	script  *fakeProvider
	exec    *fakeExecutor
	ckpts   *checkpointStore
	workdir string
	events  []core.Event
	eventsM sync.Mutex
}

func newTestRun(t *testing.T, turns ...*model.Response) *testRun {
	t.Helper()
	workdir := t.TempDir()
	tr := &testRun{
		engine:  runtime.NewEngine(runtime.Options{FileTools: true}), // the file tools' code is still tested
		script:  &fakeProvider{turns: turns},
		exec:    &fakeExecutor{},
		ckpts:   &checkpointStore{},
		workdir: workdir,
	}
	session := &core.Session{ID: "ses_test", AgentID: "agt_test"}
	task := &core.Task{
		ID:        "tsk_test",
		AgentID:   "agt_test",
		SessionID: "ses_test",
		State:     core.TaskAccepted,
		Execution: core.ExecutionConfig{Mode: core.ModeAdaptive},
	}
	tr.cfg = runtime.Config{
		Session:        session,
		Agent:          &core.Agent{ID: "agt_test"},
		Task:           task,
		Provider:       tr.script,
		Executor:       tr.exec,
		Pricing:        model.Pricing{InputPerMTok: 3, OutputPerMTok: 15},
		DefaultTimeout: 5 * time.Second,
		Workspace:      workdir,
		TranscriptPath: filepath.Join(workdir, "memory", "transcript.json"),
		Prompt:         "do the thing",
		Execution: core.ExecutionConfig{
			Mode:           core.ModeAdaptive,
			MaxRuntimeSec:  3600,
			MaxBudgetUSD:   100,
			MaxTokens:      1_000_000,
			MaxTurns:       50,
			MaxToolOutput:  64 * 1024,
			ApprovalPolicy: core.ApprovalNever,
		},
		Checkpoints: tr.ckpts,
		Events: func(e core.Event) {
			tr.eventsM.Lock()
			defer tr.eventsM.Unlock()
			tr.events = append(tr.events, e)
		},
	}
	return tr
}

func (tr *testRun) eventTypes() []string {
	tr.eventsM.Lock()
	defer tr.eventsM.Unlock()
	out := make([]string, 0, len(tr.events))
	for _, e := range tr.events {
		out = append(out, e.Type)
	}
	return out
}

func (tr *testRun) eventOfType(kind string) *core.Event {
	tr.eventsM.Lock()
	defer tr.eventsM.Unlock()
	for i := range tr.events {
		if tr.events[i].Type == kind {
			return &tr.events[i]
		}
	}
	return nil
}

func (tr *testRun) hasEvent(kind string) bool {
	for _, got := range tr.eventTypes() {
		if got == kind {
			return true
		}
	}
	return false
}

func TestRunHappyPath(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("all done", model.Usage{InputTokens: 1000, OutputTokens: 100}))
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Output != "all done" {
		t.Fatalf("output = %q", res.Output)
	}
	if res.Turns != 1 {
		t.Fatalf("turns = %d", res.Turns)
	}
	if res.Cost <= 0 {
		t.Fatalf("cost = %f", res.Cost)
	}
	if run.cfg.Task.State != core.TaskCompleted {
		t.Fatalf("task state = %s", run.cfg.Task.State)
	}
	for _, kind := range []string{"task.started", "turn.start", "model.delta", "task.completed"} {
		if !run.hasEvent(kind) {
			t.Errorf("missing event %s (got %v)", kind, run.eventTypes())
		}
	}
	// The terminal event carries the output and a resource snapshot so a
	// client can render the result from the stream alone.
	completed := run.eventOfType("task.completed")
	if completed == nil {
		t.Fatal("no task.completed event")
	}
	// elapsed_ms: clients time the turn from it (the TUI's agent view
	// replays recorded events long after they happened).
	for _, key := range []string{"output", "tokens", "cost_usd", "elapsed_ms"} {
		if _, ok := completed.Data[key]; !ok {
			t.Errorf("task.completed missing %q: %v", key, completed.Data)
		}
	}
	if completed.Data["output"] != "all done" {
		t.Errorf("task.completed output = %v", completed.Data["output"])
	}
	if run.ckpts.count() == 0 {
		t.Fatal("expected a checkpoint")
	}
	if run.ckpts.last().ExecutionState != "completed" {
		t.Fatalf("checkpoint state = %s", run.ckpts.last().ExecutionState)
	}
	// The transcript persisted, including the prompt and the final answer.
	data, err := os.ReadFile(run.cfg.TranscriptPath)
	if err != nil {
		t.Fatalf("read transcript: %v", err)
	}
	if !strings.Contains(string(data), "do the thing") || !strings.Contains(string(data), "all done") {
		t.Fatalf("transcript missing content: %s", data)
	}
}

func TestRunToolUse(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "echo hi"})),
		textTurn("done", model.Usage{}),
	)
	run.exec.results = []*sandbox.ExecResult{{Stdout: "hi\n", ExitCode: 0, Duration: 12 * time.Millisecond}}
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Turns != 2 {
		t.Fatalf("turns = %d", res.Turns)
	}
	if run.exec.lastRequest(t).Command != "echo hi" {
		t.Fatalf("command = %q", run.exec.lastRequest(t).Command)
	}
	for _, kind := range []string{"tool.start", "tool.end"} {
		if !run.hasEvent(kind) {
			t.Errorf("missing event %s", kind)
		}
	}
	start := run.eventOfType("tool.start")
	if start == nil {
		t.Fatal("no tool.start event")
	}
	if start.Data["tool"] != "bash" {
		t.Errorf("tool.start tool = %v", start.Data["tool"])
	}
	if start.Data["command"] != "echo hi" {
		t.Errorf("tool.start command = %v", start.Data["command"])
	}
	// The tool result is in the transcript the next turn saw.
	run.script.mu.Lock()
	second := run.script.requests[1]
	run.script.mu.Unlock()
	found := false
	for _, m := range second.Messages {
		if m.Role == model.RoleTool && strings.Contains(m.Content, `"stdout":"hi\n"`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("tool result not appended to the conversation: %+v", second.Messages)
	}
}

func TestRunToolUseWritesFile(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "write", map[string]any{"path": "notes.txt", "content": "hello"})),
		toolTurn(call("c2", "edit", map[string]any{"path": "notes.txt", "old_string": "hello", "new_string": "world"})),
		toolTurn(call("c3", "read", map[string]any{"path": "notes.txt"})),
		textTurn("done", model.Usage{}),
	)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(run.workdir, "notes.txt"))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(data) != "world" {
		t.Fatalf("file content = %q", data)
	}
	// The read result carried line numbering and the edited content.
	found := false
	for _, m := range run.script.requests[len(run.script.requests)-1].Messages {
		if m.Role == model.RoleTool && strings.Contains(m.Content, `1\tworld`) {
			found = true
		}
	}
	if !found {
		t.Fatal("read result missing line-numbered content")
	}
}

func TestRunRejectsPathEscape(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "write", map[string]any{"path": "../escape.txt", "content": "x"})),
		textTurn("done", model.Usage{}),
	)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(run.workdir, "..", "escape.txt")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("escape write reached outside workspace: %v", statErr)
	}
	run.script.mu.Lock()
	second := run.script.requests[1]
	run.script.mu.Unlock()
	sawDenial := false
	for _, m := range second.Messages {
		if m.Role == model.RoleTool && strings.Contains(m.Content, "escape") {
			sawDenial = true
		}
	}
	if !sawDenial {
		t.Fatalf("expected an escape denial in the transcript")
	}
}

func TestRunBudgetExceeded(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("one", model.Usage{InputTokens: 5000, OutputTokens: 100}))
	run.cfg.Execution.MaxTokens = 1000
	_, err := run.engine.Run(context.Background(), run.cfg)
	if !errors.Is(err, runtime.ErrBudgetExceeded) {
		t.Fatalf("err = %v, want budget exceeded", err)
	}
	if run.cfg.Task.State != core.TaskFailed {
		t.Fatalf("task state = %s", run.cfg.Task.State)
	}
	if !run.hasEvent("task.failed") {
		t.Fatal("missing task.failed event")
	}
}

func TestRunMaxTurns(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "true"})),
		toolTurn(call("c2", "bash", map[string]any{"command": "true"})),
		textTurn("never", model.Usage{}),
	)
	run.cfg.Execution.MaxTurns = 2
	_, err := run.engine.Run(context.Background(), run.cfg)
	if !errors.Is(err, runtime.ErrMaxTurns) {
		t.Fatalf("err = %v, want max turns", err)
	}
	if !run.hasEvent("task.failed") {
		t.Fatal("missing task.failed event")
	}
}

func TestRunCancellation(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	run := newTestRun(t, textTurn("unreachable", model.Usage{}))
	run.cfg.Provider = providerFunc(func(ctx context.Context, req model.Request) (*model.Response, error) {
		close(block)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	done := make(chan struct{})
	var res *runtime.Result
	var err error
	go func() {
		defer close(done)
		res, err = run.engine.Run(context.Background(), run.cfg)
	}()
	<-block
	run.engine.Cancel()
	<-done
	if !errors.Is(err, runtime.ErrCancelled) {
		t.Fatalf("err = %v, want cancelled", err)
	}
	if res == nil || !res.Cancelled {
		t.Fatalf("result = %+v, want Cancelled", res)
	}
	if run.cfg.Task.State != core.TaskCancelled {
		t.Fatalf("task state = %s", run.cfg.Task.State)
	}
	if !run.hasEvent("task.cancelled") {
		t.Fatal("missing task.cancelled event")
	}
}

func TestRunContextCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	block := make(chan struct{})
	run := newTestRun(t, textTurn("unreachable", model.Usage{}))
	run.cfg.Provider = providerFunc(func(got context.Context, req model.Request) (*model.Response, error) {
		close(block)
		<-got.Done()
		return nil, got.Err()
	})
	done := make(chan error)
	go func() {
		_, err := run.engine.Run(ctx, run.cfg)
		done <- err
	}()
	<-block
	cancel()
	if err := <-done; !errors.Is(err, runtime.ErrCancelled) {
		t.Fatalf("err = %v, want cancelled", err)
	}
}

func TestRunRuntimeBudgetDeadline(t *testing.T) {
	t.Parallel()
	steadytest.Within(t, "a run with a budget of 1 s", 3*time.Second, func() {
		run := newTestRun(t, textTurn("unreachable", model.Usage{}))
		// The model call blocks past the wall-clock budget; the run must stop with
		// a budget error rather than hanging.
		run.cfg.Execution.MaxRuntimeSec = 1
		run.cfg.Provider = providerFunc(func(ctx context.Context, req model.Request) (*model.Response, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
		_, err := run.engine.Run(context.Background(), run.cfg)
		if !errors.Is(err, runtime.ErrBudgetExceeded) {
			t.Fatalf("err = %v, want budget exceeded", err)
		}
		if errors.Is(err, runtime.ErrCancelled) {
			t.Fatalf("deadline reported as cancellation: %v", err)
		}
		if run.cfg.Task.State != core.TaskFailed {
			t.Fatalf("task state = %s", run.cfg.Task.State)
		}
	})
}

func TestRunPauseResume(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "true"})),
		textTurn("done", model.Usage{}),
	)
	// A paused engine holds the first model turn until Resume.
	run.engine.Pause()
	done := make(chan error, 1)
	go func() {
		_, err := run.engine.Run(context.Background(), run.cfg)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("run finished while paused: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if got := len(run.script.requests); got != 0 {
		t.Fatalf("model called while paused: %d requests", got)
	}
	run.engine.Resume()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not resume")
	}
}

func TestRunCancelWhilePaused(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("unreachable", model.Usage{}))
	run.engine.Pause()
	done := make(chan error, 1)
	go func() {
		_, err := run.engine.Run(context.Background(), run.cfg)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	run.engine.Cancel()
	select {
	case err := <-done:
		if !errors.Is(err, runtime.ErrCancelled) {
			t.Fatalf("err = %v, want cancelled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not unblock paused run")
	}
}

func TestRunApprovalDenial(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "rm -rf /tmp/x"})),
		textTurn("adapted", model.Usage{}),
	)
	run.cfg.Execution.ApprovalPolicy = core.ApprovalSensitive
	run.cfg.Approvals = func(ctx context.Context, task *core.Task, action, detail string) error {
		return errors.New("operator said no")
	}
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Output != "adapted" {
		t.Fatalf("output = %q", res.Output)
	}
	if len(run.exec.requests) != 0 {
		t.Fatalf("executor ran a denied command: %+v", run.exec.requests)
	}
	run.script.mu.Lock()
	second := run.script.requests[1]
	run.script.mu.Unlock()
	found := false
	for _, m := range second.Messages {
		if m.Role == model.RoleTool && strings.Contains(m.Content, "denied") && strings.Contains(m.Content, "operator said no") {
			found = true
		}
	}
	if !found {
		t.Fatalf("denial result missing from transcript: %+v", second.Messages)
	}
	if !run.hasEvent("task.checkpoint") {
		t.Fatal("tool error should force a checkpoint")
	}
	if run.cfg.Task.State != core.TaskCompleted {
		t.Fatalf("task state = %s", run.cfg.Task.State)
	}
}

func TestApprovalShellWriteOutsideWorkspace(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "echo hi > /etc/passwd"})),
		toolTurn(call("c2", "bash", map[string]any{"command": "echo hi > inside.txt"})),
		textTurn("done", model.Usage{}),
	)
	run.cfg.Execution.ApprovalPolicy = core.ApprovalSensitive
	var asked []string
	run.cfg.Approvals = func(ctx context.Context, task *core.Task, action, detail string) error {
		asked = append(asked, detail)
		return nil
	}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(asked) != 1 || !strings.Contains(asked[0], "/etc/passwd") {
		t.Fatalf("approval asked for %v, want only the outside write", asked)
	}
	if len(run.exec.requests) != 2 {
		t.Fatalf("executor requests = %d", len(run.exec.requests))
	}
}

func TestRunApprovalAllowed(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "sudo true"})),
		textTurn("done", model.Usage{}),
	)
	run.cfg.Execution.ApprovalPolicy = core.ApprovalAlways
	run.cfg.Approvals = func(ctx context.Context, task *core.Task, action, detail string) error {
		return nil
	}
	run.exec.results = []*sandbox.ExecResult{{ExitCode: 0}}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(run.exec.requests) != 1 {
		t.Fatalf("executor requests = %d, want 1", len(run.exec.requests))
	}
}

func TestRunTranscriptPruning(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("x", 2048)
	run := newTestRun(t,
		toolTurn(call("c1", "transcript", map[string]any{"action": "append", "content": big})),
		toolTurn(call("c2", "transcript", map[string]any{"action": "append", "content": big})),
		toolTurn(call("c3", "transcript", map[string]any{"action": "prune", "max_bytes": 1024})),
		textTurn("done", model.Usage{}),
	)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	info, err := os.Stat(run.cfg.TranscriptPath)
	if err != nil {
		t.Fatalf("stat transcript: %v", err)
	}
	// The prune call result and later entries are appended after the prune, so
	// the file may be a little larger; the big content must be gone.
	data, err := os.ReadFile(run.cfg.TranscriptPath)
	if err != nil {
		t.Fatalf("read transcript: %v", err)
	}
	if strings.Count(string(data), big) > 0 {
		t.Fatalf("pruned transcript still contains the large payload (%d bytes on disk)", info.Size())
	}
	if !run.hasEvent("memory.updated") {
		t.Fatal("missing memory.updated event")
	}
}

func TestTranscriptDirectPrune(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "transcript.json")
	tr := runtime.NewTranscript(path)
	for i := 0; i < 20; i++ {
		tr.Append(runtime.TranscriptEntry{Role: model.RoleAssistant, Content: strings.Repeat("y", 200)})
	}
	if err := tr.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := tr.Prune(600); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if got := tr.Size(); got > 600 {
		t.Fatalf("size after prune = %d, want <= 600", got)
	}
	if tr.Len() == 0 {
		t.Fatal("prune removed every entry")
	}
}

func TestTranscriptCorruptFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "transcript.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := runtime.NewTranscript(path)
	if err := tr.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if tr.Len() != 0 {
		t.Fatalf("entries = %d, want 0", tr.Len())
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatalf("expected .bak preserved: %v", err)
	}
	tr.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: "fresh"})
	if err := tr.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := tr.Load(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if tr.Len() != 1 {
		t.Fatalf("entries after reload = %d", tr.Len())
	}
}

func TestTranscriptMissingFile(t *testing.T) {
	t.Parallel()
	tr := runtime.NewTranscript(filepath.Join(t.TempDir(), "nested", "transcript.json"))
	if err := tr.Load(); err != nil {
		t.Fatalf("Load on missing file: %v", err)
	}
	if tr.Len() != 0 {
		t.Fatalf("entries = %d", tr.Len())
	}
	tr.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: "hi"})
	if err := tr.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(tr.Path()); err != nil {
		t.Fatalf("transcript not written: %v", err)
	}
}

func TestOutputTruncation(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "cat big.txt"})),
		textTurn("done", model.Usage{}),
	)
	run.cfg.Execution.MaxToolOutput = 512
	run.exec.results = []*sandbox.ExecResult{{Stdout: strings.Repeat("a", 4096)}}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	run.script.mu.Lock()
	second := run.script.requests[1]
	run.script.mu.Unlock()
	var result string
	for _, m := range second.Messages {
		if m.Role == model.RoleTool {
			result = m.Content
		}
	}
	if len(result) > 2048 {
		t.Fatalf("tool result not truncated (%d bytes)", len(result))
	}
	if !strings.Contains(result, "truncated") || !strings.Contains(result, "omitted") {
		t.Fatalf("truncation marker missing: %s", result)
	}
	if !strings.Contains(result, "out.txt") {
		t.Fatalf("truncation marker should suggest redirecting to a file: %s", result)
	}
}

func TestBashTimeoutAndBackground(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "sleep 1", "timeout_seconds": 7, "background": true})),
		textTurn("done", model.Usage{}),
	)
	run.exec.results = []*sandbox.ExecResult{{PID: 4321}}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := run.exec.lastRequest(t)
	if got.Timeout != 7*time.Second {
		t.Fatalf("timeout = %s", got.Timeout)
	}
	if !got.Background {
		t.Fatal("background flag lost")
	}
	run.script.mu.Lock()
	second := run.script.requests[1]
	run.script.mu.Unlock()
	found := false
	for _, m := range second.Messages {
		if m.Role == model.RoleTool && strings.Contains(m.Content, `"pid":4321`) {
			found = true
		}
	}
	if !found {
		t.Fatal("background pid missing from result")
	}
}

func TestToolResultStaysValidJSON(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "true"})),
		textTurn("done", model.Usage{}),
	)
	// A quote-heavy payload expands under JSON escaping; the final payload must
	// still parse even when it hits the cap.
	run.cfg.Execution.MaxToolOutput = 256
	run.exec.results = []*sandbox.ExecResult{{Stdout: strings.Repeat(`"`, 4096)}}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	run.script.mu.Lock()
	second := run.script.requests[1]
	run.script.mu.Unlock()
	for _, m := range second.Messages {
		if m.Role != model.RoleTool {
			continue
		}
		var decoded map[string]any
		if err := json.Unmarshal([]byte(m.Content), &decoded); err != nil {
			t.Fatalf("tool result is not valid JSON: %v (%d bytes)", err, len(m.Content))
		}
		if _, ok := decoded["ok"]; !ok {
			t.Fatalf("tool result lacks the ok field: %v", decoded)
		}
	}
}

func TestBashDefaultTimeout(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "true"})),
		textTurn("done", model.Usage{}),
	)
	run.cfg.DefaultTimeout = 9 * time.Second
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := run.exec.lastRequest(t).Timeout; got != 9*time.Second {
		t.Fatalf("timeout = %s, want 9s", got)
	}
}

func TestFinishToolGuided(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "finish", map[string]any{"answer": "the answer"})),
		textTurn("unreachable", model.Usage{}),
	)
	run.cfg.Execution.Mode = core.ModeGuided
	run.cfg.Task.Execution.Mode = core.ModeGuided
	run.cfg.Agent.Execution.Mode = core.ModeGuided
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Output != "the answer" {
		t.Fatalf("output = %q", res.Output)
	}
	if res.Turns != 1 {
		t.Fatalf("turns = %d", res.Turns)
	}
	// finish is only offered in guided mode.
	run.script.mu.Lock()
	first := run.script.requests[0]
	run.script.mu.Unlock()
	if !hasTool(first.Tools, "finish") {
		t.Fatal("finish tool not registered in guided mode")
	}
}

func TestFinishToolAbsentOutsideGuided(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("done", model.Usage{}))
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	run.script.mu.Lock()
	first := run.script.requests[0]
	run.script.mu.Unlock()
	if hasTool(first.Tools, "finish") {
		t.Fatal("finish tool registered outside guided mode")
	}
}

func TestUnknownToolReturnsResult(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "nonexistent", map[string]any{})),
		textTurn("done", model.Usage{}),
	)
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Output != "done" {
		t.Fatalf("output = %q", res.Output)
	}
	run.script.mu.Lock()
	second := run.script.requests[1]
	run.script.mu.Unlock()
	found := false
	for _, m := range second.Messages {
		if m.Role == model.RoleTool && strings.Contains(m.Content, "unknown tool") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected unknown-tool result in the transcript")
	}
}

func TestCheckpointEveryFiveTurns(t *testing.T) {
	t.Parallel()
	turns := make([]*model.Response, 0, 6)
	for i := 0; i < 5; i++ {
		turns = append(turns, toolTurn(call(fmt.Sprintf("c%d", i), "bash", map[string]any{"command": "true"})))
	}
	turns = append(turns, textTurn("done", model.Usage{}))
	run := newTestRun(t, turns...)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var periodic bool
	for _, cp := range run.ckpts.saved {
		if cp.Turn == 5 && cp.ExecutionState == "running" {
			periodic = true
		}
	}
	if !periodic {
		t.Fatalf("expected a routine checkpoint at turn 5, got %+v", run.ckpts.saved)
	}
}

func TestWorkspaceLayout(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ws, err := runtime.NewWorkspace(root, "ses_abc")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	for _, dir := range []string{ws.Workspace, ws.Artifact, ws.Memory} {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			t.Fatalf("missing dir %s: %v", dir, err)
		}
	}
	ref, sum, err := ws.WriteArtifact("report.txt", []byte("data"))
	if err != nil {
		t.Fatalf("WriteArtifact: %v", err)
	}
	if ref != "artifact://ses_abc/report.txt" {
		t.Fatalf("ref = %q", ref)
	}
	if !strings.HasPrefix(sum, "sha256:") || len(sum) != len("sha256:")+64 {
		t.Fatalf("checksum = %q", sum)
	}
	if _, err := ws.Resolve("../x"); err == nil {
		t.Fatal("expected escape rejection")
	}
	if _, err := ws.Resolve("/etc/passwd"); err == nil {
		t.Fatal("expected absolute path rejection")
	}
	if _, err := runtime.NewWorkspace(root, "../evil"); err == nil {
		t.Fatal("expected unsafe session id rejection")
	}
}

func TestMeter(t *testing.T) {
	t.Parallel()
	start := time.Unix(1000, 0)
	m := runtime.NewMeter(core.ExecutionConfig{
		MaxTokens:     1000,
		MaxBudgetUSD:  1,
		MaxRuntimeSec: 60,
		MaxTurns:      2,
	}, start)
	pricing := model.Pricing{InputPerMTok: 1, OutputPerMTok: 1}
	if err := m.Add(model.Usage{InputTokens: 400, OutputTokens: 100}, pricing, start.Add(time.Second)); err != nil {
		t.Fatalf("Add: %v", err)
	}
	tokens, cost, dur := m.Remaining(start.Add(time.Second))
	if tokens != 500 {
		t.Fatalf("remaining tokens = %d", tokens)
	}
	if cost <= 0.99 || cost > 1 {
		t.Fatalf("remaining cost = %f", cost)
	}
	if dur != 59*time.Second {
		t.Fatalf("remaining runtime = %s", dur)
	}
	if err := m.ReserveTurn(); err != nil {
		t.Fatalf("ReserveTurn 1: %v", err)
	}
	if err := m.ReserveTurn(); err != nil {
		t.Fatalf("ReserveTurn 2: %v", err)
	}
	if err := m.ReserveTurn(); !errors.Is(err, runtime.ErrMaxTurns) {
		t.Fatalf("ReserveTurn 3 = %v", err)
	}
	if err := m.Add(model.Usage{InputTokens: 10_000}, pricing, start.Add(2*time.Second)); !errors.Is(err, runtime.ErrBudgetExceeded) {
		t.Fatalf("Add over budget = %v", err)
	}
	snap := m.Snapshot(start.Add(2 * time.Second))
	if snap.UsedTokens == 0 || snap.UsedCost == 0 {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestMeterRuntimeExceeded(t *testing.T) {
	t.Parallel()
	start := time.Unix(1000, 0)
	m := runtime.NewMeter(core.ExecutionConfig{MaxTokens: 100, MaxRuntimeSec: 5}, start)
	err := m.Add(model.Usage{InputTokens: 1}, model.Pricing{}, start.Add(6*time.Second))
	if !errors.Is(err, runtime.ErrBudgetExceeded) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "runtime") {
		t.Fatalf("error lacks runtime detail: %v", err)
	}
}

func TestNoProvider(t *testing.T) {
	t.Parallel()
	run := newTestRun(t)
	run.cfg.Provider = nil
	_, err := run.engine.Run(context.Background(), run.cfg)
	if !errors.Is(err, runtime.ErrNoModel) {
		t.Fatalf("err = %v", err)
	}
}

// Every task call runs in the background: the tool returns "dispatched" at
// once and the delegator still gets the work.
func TestDelegation(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "task", map[string]any{"agent_id": "agt_child", "input": "subtask", "wait": true})),
		textTurn("done", model.Usage{}),
	)
	got := make(chan string, 1)
	e := runtime.NewEngine(runtime.Options{})
	e.SetDelegator(delegatorFunc(func(ctx context.Context, agentID, input string) (string, error) {
		if !runtime.DelegationOptionsFrom(ctx).Background {
			t.Errorf("delegation not marked background")
		}
		got <- agentID + ":" + input
		return "child answer", nil
	}))
	run.engine = e
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	select {
	case g := <-got:
		if g != "agt_child:subtask" {
			t.Fatalf("delegate got %q", g)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("delegation never ran")
	}
	res := toolResults(run.script.requests[1])
	if len(res) != 1 || !strings.Contains(res[0], `"status":"dispatched"`) || !strings.Contains(res[0], "Do not start it again.") {
		t.Fatalf("even wait:true must dispatch in the background: %v", res)
	}
}

// TestDelegationOptionsReachDelegator checks that the task tool's description
// and wait flag travel to the delegator on the context, and that a background
// spawn reports "Backgrounded agent" on its tool.end summary.
func TestDelegationOptionsReachDelegator(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "task", map[string]any{
			"agent_id": "helper", "input": "subtask", "description": "Survey code", "wait": false, "model": "haiku",
		})),
		textTurn("done", model.Usage{}),
	)
	got := make(chan runtime.DelegationOptions, 1)
	e := runtime.NewEngine(runtime.Options{})
	e.SetDelegator(delegatorFunc(func(ctx context.Context, agentID, input string) (string, error) {
		got <- runtime.DelegationOptionsFrom(ctx)
		return "child answer", nil
	}))
	var mu sync.Mutex
	var summaries []string
	run.cfg.Events = func(ev core.Event) {
		if ev.Type == "tool.end" {
			mu.Lock()
			s, _ := ev.Data["summary"].(string)
			summaries = append(summaries, s)
			mu.Unlock()
		}
	}
	run.engine = e
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	select {
	case opts := <-got:
		if opts.Description != "Survey code" || !opts.Background || opts.Model != "haiku" || opts.Placed {
			t.Fatalf("options = %+v", opts)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("background delegation never ran")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(summaries) != 1 || !strings.HasPrefix(summaries[0], "Backgrounded agent") {
		t.Fatalf("summaries = %q", summaries)
	}
}

func hasTool(tools []model.ToolSchema, name string) bool {
	for _, t := range tools {
		if t.Name == name {
			return true
		}
	}
	return false
}

type providerFunc func(ctx context.Context, req model.Request) (*model.Response, error)

func (f providerFunc) Name() string { return "func" }
func (f providerFunc) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	return f(ctx, req)
}

type delegatorFunc func(ctx context.Context, agentID, input string) (string, error)

func (f delegatorFunc) Delegate(ctx context.Context, agentID, input string) (string, error) {
	return f(ctx, agentID, input)
}

// placing is a delegator with one place for a subagent.
type placing struct {
	delegatorFunc
	free chan struct{}
}

func (p placing) Place(context.Context) (func(), error) {
	select {
	case <-p.free:
		return func() { p.free <- struct{}{} }, nil
	default:
		return nil, errors.New("Concurrent subagent limit reached")
	}
}

// A call for which there is no place is refused at once and starts nothing;
// the place is free again when the agent has ended (card #425).
func TestSubagentsOverTheLimit(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(
			call("c1", "task", map[string]any{"agent_id": "a", "input": "one"}),
			call("c2", "task", map[string]any{"agent_id": "b", "input": "two"}),
		),
		textTurn("done", model.Usage{}),
	)
	end := make(chan struct{})
	p := placing{free: make(chan struct{}, 1)}
	p.free <- struct{}{}
	p.delegatorFunc = func(ctx context.Context, _, _ string) (string, error) {
		if !runtime.DelegationOptionsFrom(ctx).Placed {
			t.Error("the delegator is not told of the place")
		}
		<-end
		return "answer", nil
	}
	run.engine.SetDelegator(p)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	res := strings.Join(toolResults(run.script.requests[1]), "\n")
	if strings.Count(res, `"status":"dispatched"`) != 1 || strings.Count(res, "Concurrent subagent limit reached") != 1 {
		t.Errorf("results: %s", res)
	}
	close(end)
	select {
	case <-p.free:
	case <-time.After(10 * time.Second):
		t.Error("the place was not given back")
	}
}

// Two Agent (task) calls in one turn run at the same time: each child
// waits until the other has started, so running them in order would hang.
func TestParallelSubagents(t *testing.T) {
	t.Parallel()
	tr := newTestRun(t,
		toolTurn(
			call("c1", "task", map[string]any{"agent_id": "agt_a", "input": "one", "description": "First"}),
			call("c2", "task", map[string]any{"agent_id": "agt_b", "input": "two", "description": "Second"}),
		),
		textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}),
	)
	var started sync.WaitGroup
	started.Add(2)
	both := make(chan struct{})
	go func() { started.Wait(); close(both) }()
	answers := make(chan string, 2)
	tr.engine.SetDelegator(delegatorFunc(func(ctx context.Context, agentID, input string) (string, error) {
		started.Done()
		select {
		case <-both:
			answers <- "answer from " + agentID
			return "answer from " + agentID, nil
		case <-time.After(5 * time.Second):
			answers <- "serial"
			return "", errors.New("subagents ran one after the other")
		}
	}))
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		select {
		case a := <-answers:
			if a == "serial" {
				t.Fatal("subagents ran one after the other")
			}
		case <-time.After(10 * time.Second):
			t.Fatal("subagents never finished")
		}
	}
}

func TestRunSystemPromptFlags(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
	run.cfg.Task.Metadata = map[string]string{"append_system_prompt": "Answer in French."}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	sys := run.script.requests[0].System
	if !strings.Contains(sys, "## Doing tasks") || !strings.HasSuffix(strings.TrimSpace(strings.Split(sys, "## Learned")[0]), "Answer in French.") {
		t.Fatalf("appended prompt missing or misplaced:\n%s", sys)
	}

	run = newTestRun(t, textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
	run.cfg.Task.Metadata = map[string]string{"system_prompt": "You are a pirate."}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	sys = run.script.requests[0].System
	if !strings.HasPrefix(sys, "You are a pirate.") || strings.Contains(sys, "## Doing tasks") {
		t.Fatalf("system prompt not replaced:\n%s", sys)
	}
}

func TestDenyRuleNamingToolRemovesIt(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
	run.cfg.Rules = &runtime.PermissionRules{Deny: []string{"Write", "Bash(rm *)"}}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, s := range run.script.requests[0].Tools {
		names[s.Name] = true
	}
	if names["write"] || !names["bash"] || !names["edit"] {
		t.Fatalf("tools offered: %v", names)
	}
}

func TestRunStructuredOutput(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		textTurn("three colours", model.Usage{InputTokens: 1, OutputTokens: 1}),
		toolTurn(model.ToolCall{ID: "c1", Name: "structured_output", Arguments: `{"count":"3"}`}),
		toolTurn(model.ToolCall{ID: "c2", Name: "structured_output", Arguments: `{"count":3,"names":["red","yellow","blue"]}`}),
	)
	run.cfg.Task.Metadata = map[string]string{"json_schema": `{"type":"object","properties":{"count":{"type":"integer"},"names":{"type":"array","items":{"type":"string"}}},"required":["count","names"]}`}
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != `{"count":3,"names":["red","yellow","blue"]}` {
		t.Fatalf("output %q", res.Output)
	}
	first := run.script.requests[0]
	if first.Tools[0].Name != "structured_output" || !strings.Contains(first.System, "call structured_output") {
		t.Fatalf("tool not offered first or prompt silent: %v", first.Tools[0].Name)
	}
	// The text answer was sent back; the wrong type was refused.
	if len(run.script.requests) != 3 || !strings.Contains(fmt.Sprint(run.script.requests[2].Messages), "$.names is required") {
		t.Fatalf("requests %d; third: %v", len(run.script.requests), run.script.requests[len(run.script.requests)-1].Messages)
	}
	done := run.eventOfType("task.completed")
	so, _ := done.Data["structured_output"].(map[string]any)
	if so["count"] != 3.0 {
		t.Fatalf("structured_output %v", done.Data)
	}
}

func TestToolsMetadataLimitsBuiltins(t *testing.T) {
	t.Parallel()
	for spec, want := range map[string][]string{"Bash,Read": {"bash", "read"}, "none": {}} {
		run := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
		run.cfg.Task.Metadata = map[string]string{"tools": spec}
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range run.script.requests[0].Tools {
			if s.Name != "finish" {
				got = append(got, s.Name)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("--tools %q offered %v, want %v", spec, got, want)
		}
	}
}

func TestDisableSkillsRemovesSkillTool(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
	run.cfg.Skills = testSkills(t)
	run.cfg.Task.Metadata = map[string]string{"disable_skills": "true"}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	for _, s := range run.script.requests[0].Tools {
		if s.Name == "skill" {
			t.Fatal("skill tool offered")
		}
	}
}

// A run that awaits its background agents (print mode, a subagent) does not
// end with "I've asked a subagent…": it waits for the agent, gets its answer
// as a notice, and answers with it. An interactive run ends at once.
func TestRunAwaitsBackgroundAgents(t *testing.T) {
	t.Parallel()
	for _, await := range []bool{true, false} {
		await := await
		run := newTestRun(t,
			toolTurn(call("c1", "task", map[string]any{"agent_id": "counter", "input": "count", "description": "Count lines"})),
			textTurn("asked a subagent", model.Usage{}),
			textTurn("main.go has 2 lines", model.Usage{}),
		)
		run.cfg.Shells = runtime.NewShells()
		if await {
			run.cfg.Task.Metadata = map[string]string{"await_background_agents": "true"}
		}
		release := make(chan struct{})
		run.engine.SetDelegator(delegatorFunc(func(ctx context.Context, agentID, input string) (string, error) {
			<-release
			return "2 lines", nil
		}))
		if await {
			// The agent finishes only after the model has answered without
			// it ("asked a subagent"), so the run has to wait for it.
			go func() {
				for {
					run.script.mu.Lock()
					n := len(run.script.requests)
					run.script.mu.Unlock()
					if n >= 2 {
						time.Sleep(50 * time.Millisecond)
						close(release)
						return
					}
					time.Sleep(5 * time.Millisecond)
				}
			}()
		} else {
			// The agent outlives the interactive run (released after it).
			defer close(release)
		}
		var end map[string]any
		run.cfg.Events = func(ev core.Event) {
			if ev.Type == "task.completed" {
				end = ev.Data
			}
		}
		res, err := run.engine.Run(context.Background(), run.cfg)
		if err != nil {
			t.Fatal(err)
		}
		// Card #P38: the answer before the wait is not lost.
		if earlier, _ := end["earlier_results"].([]string); await != slices.Equal(earlier, []string{"asked a subagent"}) || !await && earlier != nil {
			t.Fatalf("await %v: earlier %q", await, earlier)
		}
		if await {
			if res.Output != "main.go has 2 lines" || len(run.script.requests) != 3 {
				t.Fatalf("await: output %q after %d calls", res.Output, len(run.script.requests))
			}
			last := run.script.requests[2].Messages
			if m := last[len(last)-1]; m.Role != model.RoleUser || !strings.Contains(m.Content, "2 lines") {
				t.Fatalf("agent's answer not given to the model: %+v", m)
			}
		} else if res.Output != "asked a subagent" {
			t.Fatalf("interactive: output %q", res.Output)
		}
	}
}

// read, write and edit are not offered to the model (the owner removed them
// from its toolset); the engine option brings them back, so their code stays.
// read shows images too, so view_image (PRD-073) is there only without it.
func TestFileToolsHiddenFromModel(t *testing.T) {
	t.Parallel()
	for _, on := range []bool{false, true} {
		run := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
		run.engine = runtime.NewEngine(runtime.Options{FileTools: on})
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		req := run.script.requests[0]
		names := map[string]bool{}
		for _, s := range req.Tools {
			names[s.Name] = true
			if !on && (strings.Contains(s.Description, "edit needs") || strings.Contains(s.Description, "with write")) {
				t.Fatalf("%s's description still mentions read/edit: %s", s.Name, s.Description)
			}
		}
		if names["read"] != on || names["view_image"] == on || names["edit"] != on || names["write"] != on || !names["bash"] {
			t.Fatalf("FileTools=%v: tools %v", on, names)
		}
		if !on && (strings.Contains(req.System, "read over cat") || strings.Contains(req.System, "edit over sed") || strings.Contains(req.System, "Use write")) {
			t.Fatal("system prompt still points the model at the file tools")
		}
	}
}

// TestUnlimitedExecutionNoBudget: an Unlimited config never breaches tokens,
// cost, turns or wall time, so a long subagent run is not cut off. The
// executor's effectiveExecution also clears the default limits for it.
func TestUnlimitedExecutionNoBudget(t *testing.T) {
	t.Parallel()
	start := time.Unix(1000, 0)
	m := runtime.NewMeter(core.ExecutionConfig{Unlimited: true}, start)
	// A huge usage, and a time far past any default 1h window.
	if err := m.Add(model.Usage{InputTokens: 50_000_000, OutputTokens: 10_000_000}, model.Pricing{InputPerMTok: 100, OutputPerMTok: 100}, start.Add(48*time.Hour)); err != nil {
		t.Fatalf("unlimited meter breached: %v", err)
	}
	for i := 0; i < 1000; i++ {
		if err := m.ReserveTurn(); err != nil {
			t.Fatalf("turn %d: unlimited meter capped turns: %v", i, err)
		}
	}
}

// TestEffectiveExecutionUnlimited: an Unlimited task config reaches the run's
// effective execution with every limit cleared, even though Defaults and the
// parent budget would otherwise refill them.
func TestEffectiveExecutionUnlimited(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("done", model.Usage{}))
	run.cfg.Task.Execution = core.ExecutionConfig{Unlimited: true, MaxTokens: 0, MaxTurns: 0, MaxRuntimeSec: 0, MaxBudgetUSD: 0}
	run.cfg.Execution = core.ExecutionConfig{MaxTokens: 1_000_000, MaxTurns: 50, MaxRuntimeSec: 3600, MaxBudgetUSD: 100}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	// The run must not have failed with a budget breach; a completed run is
	// enough (the harness fails the run on ErrBudgetExceeded).
	if run.cfg.Task.State != core.TaskCompleted {
		t.Fatalf("state = %s", run.cfg.Task.State)
	}
}

// sessionIDProvider records the session id each model call's context carries.
type sessionIDProvider struct {
	model.Provider
	mu  sync.Mutex
	ids []string
}

func (p *sessionIDProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	p.mu.Lock()
	p.ids = append(p.ids, model.SessionIDFrom(ctx))
	p.mu.Unlock()
	return p.Provider.Complete(ctx, req)
}

func TestRunCarriesSessionID(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"own session", context.Background(), "ses_test"},
		// A subagent's run inside a conversation keeps that conversation's id.
		{"inside a conversation", model.WithSessionID(context.Background(), "ses_root"), "ses_root"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			run := newTestRun(t, textTurn("done", model.Usage{InputTokens: 1, OutputTokens: 1}))
			rec := &sessionIDProvider{Provider: run.cfg.Provider}
			run.cfg.Provider = rec
			if _, err := run.engine.Run(tc.ctx, run.cfg); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(rec.ids) == 0 {
				t.Fatal("no model call")
			}
			for _, id := range rec.ids {
				if id != tc.want {
					t.Fatalf("session id = %q, want %q", id, tc.want)
				}
			}
		})
	}
}

func TestMeterAccumulatesCacheWrites(t *testing.T) {
	t.Parallel()
	m := runtime.NewMeter(core.ExecutionConfig{Unlimited: true}, time.Unix(1000, 0))
	pricing := model.Pricing{InputPerMTok: 1, OutputPerMTok: 1, CacheWritePerMTok: 2}
	if err := m.Add(model.Usage{InputTokens: 10, OutputTokens: 5, CacheRead: 100, CacheWrite: 40}, pricing, time.Unix(1001, 0)); err != nil {
		t.Fatal(err)
	}
	u := m.Usage()
	if u.InputTokens != 10 || u.OutputTokens != 5 || u.CacheRead != 100 || u.CacheWrite != 40 {
		t.Fatalf("usage = %+v", u)
	}
	want := model.UsageCost(model.Usage{InputTokens: 10, OutputTokens: 5, CacheRead: 100, CacheWrite: 40}, pricing)
	if got := m.Cost(); got != want {
		t.Fatalf("cost = %v, want %v", got, want)
	}
}

// A "/name" that nothing here answers to reaches the model with a note that
// it did not run; text, skills and --disable-slash-commands get none.
func TestUnknownCommandNote(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		prompt, disable string
		note            bool
	}{
		{"/hepl me", "", true}, {"/var/log/syslog is full", "", false}, {"hello", "", false},
		{"/hepl me", "true", false}, {"/" + testSkills(t)[0].Name + " x", "true", false}, {"/" + testSkills(t)[0].Name + " x", "", false},
	} {
		run := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
		run.cfg.Skills = testSkills(t)
		run.cfg.Prompt = tc.prompt
		run.cfg.Task.Metadata = map[string]string{"disable_skills": tc.disable}
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		sent := fmt.Sprint(run.script.requests[0].Messages)
		if got := strings.Contains(sent, "Nothing was run for it."); got != tc.note {
			t.Errorf("%q disable=%q: note %v, want %v", tc.prompt, tc.disable, got, tc.note)
		}
		if tc.disable == "true" && strings.Contains(sent, "<command-name>") {
			t.Errorf("%q ran a skill: %s", tc.prompt, sent)
		}
	}
}
