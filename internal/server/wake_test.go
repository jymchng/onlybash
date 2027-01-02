package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// fnProvider answers each request with fn and checks that no two requests of
// one session overlap.
type fnProvider struct {
	fn     func(ctx context.Context, req model.Request) (*model.Response, error)
	judged func(facts string) // sees what the judge gets
	// verdict is the judge's answer; nil allows everything.
	verdict func(facts string) string
}

func (p *fnProvider) Name() string { return "fake" }
func (p *fnProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	if req.Judge {
		if p.judged != nil {
			p.judged(req.Messages[0].Content)
		}
		if p.verdict != nil {
			return say(p.verdict(req.Messages[0].Content))
		}
		return model.JudgeAllows()
	}
	return p.fn(ctx, req)
}

func say(text string) (*model.Response, error) {
	return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: text}}, nil
}

func lastMessage(req model.Request) string { return req.Messages[len(req.Messages)-1].Content }

type wakeHarness struct {
	provider *fnProvider
	t        *testing.T
	srv      *Server
	clock    *fakeClock
	agent    *core.Agent
	h        http.Handler
}

func newWakeHarness(t *testing.T, fn func(ctx context.Context, req model.Request) (*model.Response, error)) *wakeHarness {
	t.Helper()
	return newHarnessWith(t, fn, Options{})
}

// newHarnessWith is newWakeHarness with a store or state file of the test's.
func newHarnessWith(t *testing.T, fn func(ctx context.Context, req model.Request) (*model.Response, error), opts Options) *wakeHarness {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	c := newFakeClock()
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "machine-test", DataDir: t.TempDir(), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1"}
	if opts.StatePath != "" {
		cfg.DataDir = filepath.Dir(opts.StatePath)
	}
	provider := &fnProvider{fn: fn}
	opts.Version, opts.Provider, opts.LocalProjects, opts.clock = "test", provider, true, c
	srv, err := New(context.Background(), cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	now := core.Now()
	exec := core.DefaultExecutionConfig()
	agent := &core.Agent{ID: "agt_test", Name: "t", Model: "fake-1", Provider: "fake", Runtime: core.RuntimeFreehand,
		Execution: exec, Sandbox: core.SandboxConfig{Executor: "local"}, Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := srv.Store.CreateAgent(context.Background(), agent); err != nil && !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	return &wakeHarness{provider: provider, t: t, srv: srv, clock: c, agent: agent, h: srv.Handler()}
}

// submit posts a task as a client does and returns its id.
func (w *wakeHarness) submit(session, input string, meta map[string]string) (string, error) {
	body, _ := json.Marshal(map[string]any{"input": input, "session_id": session, "metadata": meta})
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/agents/"+w.agent.ID+"/tasks", strings.NewReader(string(body))))
	var ref struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ref); err != nil || rec.Code != http.StatusAccepted {
		return "", fmt.Errorf("submit: %d %s", rec.Code, rec.Body)
	}
	return ref.TaskID, nil
}

func (w *wakeHarness) mustSubmit(session, input string, meta map[string]string) string {
	w.t.Helper()
	id, err := w.submit(session, input, meta)
	if err != nil {
		w.t.Fatal(err)
	}
	return id
}

var interactive = map[string]string{InteractiveKey: "true"}

// session runs a first prompt and returns its idle session.
func (w *wakeHarness) session(meta map[string]string) string {
	w.t.Helper()
	id := w.mustSubmit("", "hello", meta)
	sid := waitTask(w.t, w.srv, id).SessionID
	w.quiet(sid)
	return sid
}

// quiet waits until no run of the session is left.
func (w *wakeHarness) quiet(sid string) {
	w.t.Helper()
	eventually(w.t, "session idle", func() bool {
		_, idle, err := w.srv.turns.idle(context.Background(), sid)
		return err == nil && idle
	})
}

func (w *wakeHarness) tasks(sid string) []*core.Task {
	w.t.Helper()
	ts, err := w.srv.Store.ListTasks(context.Background(), store.TaskFilter{SessionID: sid, Roots: true})
	if err != nil {
		w.t.Fatal(err)
	}
	return ts
}

func (w *wakeHarness) wakes(sid string) []*core.Task {
	var out []*core.Task
	for _, k := range w.tasks(sid) {
		if k.Metadata[core.MetaWake] != "" {
			out = append(out, k)
		}
	}
	return out
}

func okProvider(context.Context, model.Request) (*model.Response, error) { return say("ok") }

func bashCall(id, cmd string, extra map[string]any) *model.Response {
	args := map[string]any{"command": cmd}
	for k, v := range extra {
		args[k] = v
	}
	return toolCall(id, "bash", args)
}

func toolCall(id, name string, args map[string]any) *model.Response {
	raw, err := json.Marshal(args)
	if err != nil {
		panic(err)
	}
	return &model.Response{Message: model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: id, Name: name, Arguments: string(raw)}}}}
}

// S065-5: no client is attached; a background shell ends and one wake runs.
func TestWakeWhenShellEnds(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "go")
	var got atomic.Value
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		switch last := lastMessage(req); {
		case last == "start it":
			return bashCall("c1", "until [ -e "+filepath.ToSlash(gate)+" ]; do sleep 0.01; done", map[string]any{"run_in_background": true, "description": "the build"}), nil
		case strings.Contains(last, core.WakeShellInput):
			got.Store(last)
		}
		return say("ok")
	})
	id := w.mustSubmit("", "start it", interactive)
	sid := waitTask(t, w.srv, id).SessionID
	w.quiet(sid)
	w.clock.Advance(time.Minute)
	if n := len(w.wakes(sid)); n != 0 {
		for _, sh := range w.srv.shells.List(sid) {
			full, _ := w.srv.shells.Get(sh.ID)
			t.Logf("the shell: %s: %q", sh.State, full.Output)
		}
		t.Fatalf("%d wakes while the shell runs", n)
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "wake scheduled", func() bool { return w.srv.turns.pending() == 1 })
	if tasks, _ := w.srv.Activity(); tasks != 1 || w.srv.IdleFor() != 0 {
		t.Fatalf("a pending wake must keep the daemon up: activity %d, idle %v", tasks, w.srv.IdleFor())
	}
	w.clock.Advance(wakeGather)
	wakes := w.wakes(sid)
	if len(wakes) != 1 || wakes[0].Metadata[core.MetaWake] != core.WakeShell {
		t.Fatalf("wakes: %+v", wakes)
	}
	waitTask(t, w.srv, wakes[0].ID)
	w.quiet(sid)
	if s, _ := got.Load().(string); !strings.Contains(s, "the build") {
		t.Fatalf("the wake did not get the notice: %q", s)
	}
	w.clock.Advance(time.Hour)
	if n := len(w.wakes(sid)); n != 1 {
		t.Fatalf("%d wakes for one end", n)
	}
}

// S065-6: prompts race wakes; runs never overlap, each notice arrives once.
func TestWakeRacesPrompt(t *testing.T) {
	var active atomic.Int32
	var mu sync.Mutex
	seen := map[string]int{}
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		if active.Add(1) > 1 {
			t.Error("two turns of one session overlap")
		}
		defer active.Add(-1)
		last := lastMessage(req)
		mu.Lock()
		for _, f := range strings.Fields(last) {
			if strings.HasPrefix(f, "notice-") {
				seen[f]++
			}
		}
		mu.Unlock()
		return say("ok")
	})
	sid := w.session(interactive)
	for i := range 100 {
		w.srv.shells.AgentEnded(sid, fmt.Sprintf("notice-%d", i))
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); w.clock.Advance(wakeSpacing + wakeGather) }()
		go func() {
			defer wg.Done()
			if _, err := w.submit(sid, "prompt", interactive); err != nil {
				t.Error(err)
			}
		}()
		wg.Wait()
		w.quiet(sid)
	}
	mu.Lock()
	defer mu.Unlock()
	for i := range 100 {
		if n := seen[fmt.Sprintf("notice-%d", i)]; n != 1 {
			t.Errorf("notice %d delivered %d times", i, n)
		}
	}
}

// S065-7: older terminals submit the wake themselves.
func TestWakeSubmittedByOldClients(t *testing.T) {
	release := make(chan struct{})
	w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		if strings.Contains(lastMessage(req), core.WakeAgentInput) {
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return say("ok")
	})
	sid := w.session(interactive)
	w.srv.shells.AgentEnded(sid, "done")
	a := w.mustSubmit(sid, core.WakeAgentInput, interactive)
	b := w.mustSubmit(sid, core.WakeAgentInput, interactive)
	w.clock.Advance(wakeGather)
	close(release)
	waitTask(t, w.srv, a)
	w.quiet(sid)
	c := w.mustSubmit(sid, core.WakeAgentInput, interactive) // nothing pending any more
	if wakes := w.wakes(sid); len(wakes) != 1 || a != wakes[0].ID || b != a || c != a || len(w.tasks(sid)) != 2 {
		t.Fatalf("a=%s b=%s c=%s wakes=%d tasks=%d", a, b, c, len(wakes), len(w.tasks(sid)))
	}
}

// S065-8: the notice of a turn that was cancelled is not lost.
func TestWakeAfterCancelledTurn(t *testing.T) {
	inCall, finish := make(chan struct{}), make(chan struct{})
	w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		if strings.HasSuffix(lastMessage(req), "long") {
			close(inCall)
			<-ctx.Done()
			<-finish // the run unwinds slowly
			return nil, ctx.Err()
		}
		return say("ok")
	})
	sid := w.session(interactive)
	id := w.mustSubmit(sid, "long", interactive)
	<-inCall
	w.srv.shells.AgentEnded(sid, "done")
	w.clock.Advance(wakeGather)
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/tasks/"+id+"/cancel", nil))
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	w.srv.turns.poke(sid)
	w.clock.Advance(wakeGather)
	if n := len(w.wakes(sid)); n != 0 {
		t.Fatal("woke before the cancelled run had stopped")
	}
	close(finish)
	w.quiet(sid)
	eventually(t, "retry scheduled", func() bool { return w.srv.turns.pending() == 1 })
	w.clock.Advance(wakeGather)
	if n := len(w.wakes(sid)); n != 1 {
		t.Fatalf("%d wakes after the cancelled turn", n)
	}
}

// S065-9: the cap, the spacing and the sessions that never wake.
func TestWakeCapAndSpacing(t *testing.T) {
	w := newWakeHarness(t, okProvider)
	sid := w.session(interactive)
	event := func(d time.Duration) int {
		w.srv.shells.AgentEnded(sid, "done")
		w.clock.Advance(d)
		w.quiet(sid)
		return len(w.wakes(sid))
	}
	if n := event(wakeGather); n != 1 {
		t.Fatalf("%d wakes", n)
	}
	if n := event(wakeGather); n != 1 {
		t.Fatal("a second wake within the spacing")
	}
	w.clock.Advance(wakeSpacing)
	w.quiet(sid)
	if n := len(w.wakes(sid)); n != 2 {
		t.Fatalf("the spaced wake did not follow: %d", n)
	}
	for range 20 {
		event(time.Minute)
	}
	if n := len(w.wakes(sid)); n != 10 {
		t.Fatalf("%d wakes in a row, want the cap of 10", n)
	}
	if !w.srv.turns.WakeHeld(context.Background(), sid) || w.srv.turns.pending() != 0 {
		t.Fatal("at the cap notices are held and nothing keeps the daemon up")
	}
	// An older client cannot get around the cap, nor a forged wake key.
	if id := w.mustSubmit(sid, core.WakeAgentInput, interactive); id != w.wakes(sid)[9].ID {
		t.Fatal("an old client's wake passed the cap")
	}
	// Another agent's message is not a person.
	w.mustSubmit(sid, "hi", map[string]string{InteractiveKey: "true", "message_from": "ses_x"})
	w.quiet(sid)
	if n := event(time.Minute); n != 10 {
		t.Fatal("a message reset the cap")
	}
	id := w.mustSubmit(sid, "I am back", map[string]string{InteractiveKey: "true", core.MetaWake: "agent"})
	if k := waitTask(t, w.srv, id); k.Metadata[core.MetaWake] != "" {
		t.Fatal("a client set the wake key")
	}
	w.quiet(sid)
	if n := event(time.Minute); n != 11 {
		t.Fatalf("a prompt must reset the cap: %d wakes", n)
	}
}

func TestWakeNotEligible(t *testing.T) {
	w := newWakeHarness(t, okProvider)
	never := func(what, sid string, before int) {
		t.Helper()
		w.srv.shells.AgentEnded(sid, "done")
		w.clock.Advance(time.Hour)
		if n := len(w.tasks(sid)); n != before {
			t.Errorf("%s: a wake started", what)
		}
	}
	never("print mode", w.session(nil), 1)

	ctx := context.Background()
	sid := w.session(interactive)
	now := core.Now()
	run := &core.WorkflowRun{ID: "wfr_1", SessionID: sid, Workflow: "goal-flow", State: core.WorkflowPaused, Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := w.srv.Store.CreateWorkflowRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	never("active workflow", sid, 1)

	child := w.session(interactive)
	if err := w.srv.Store.CreateSession(ctx, &core.Session{ID: "ses_child", AgentID: w.agent.ID, Status: core.SessionRunning, Version: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := w.srv.Store.CreateTask(ctx, &core.Task{ID: "tsk_child", AgentID: w.agent.ID, SessionID: "ses_child", ParentTaskID: w.tasks(child)[0].ID,
		State: core.TaskCompleted, Metadata: interactive, CreatedAt: now, Version: 1}); err != nil {
		t.Fatal(err)
	}
	never("subagent session", "ses_child", 0)

	if err := config.SetSetting("backgroundWake", "false"); err != nil {
		t.Fatal(err)
	}
	never("backgroundWake off", w.session(interactive), 1)
}

// S065-10: a wake keeps the turn's restrictions and the mode chosen since.
func TestWakeKeepsToolsAndCurrentMode(t *testing.T) {
	var tools atomic.Int32
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		tools.Store(int32(len(req.Tools)))
		return say("ok")
	})
	sid := w.session(map[string]string{InteractiveKey: "true", "tools": "bash", "new_session_id": "", "workflow_phase": "x"})
	want := tools.Load()
	w.srv.modes.Set(sid, core.PermPlan)
	w.srv.shells.AgentEnded(sid, "done")
	w.clock.Advance(wakeGather)
	w.quiet(sid)
	k := w.wakes(sid)[0]
	if k.Metadata["tools"] != "bash" || k.Metadata["workflow_phase"] != "" || tools.Load() != want {
		t.Fatalf("metadata %v, %d tools, want %d", k.Metadata, tools.Load(), want)
	}
	if m, _ := w.srv.modes.Get(sid); m != core.PermPlan || runPermissionMode(w.srv.executor, k, &core.Session{ID: sid}) != core.PermPlan {
		t.Fatalf("the wake changed the mode to %s", m)
	}
}

// S065-11: a prompt waits for a wake, but not while the wake asks a person.
func TestPromptBehindWake(t *testing.T) {
	step := make(chan struct{})
	w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		if strings.Contains(lastMessage(req), core.WakeAgentInput) {
			select {
			case <-step:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return toolCall("q", "ask_user_question", map[string]any{"questions": []any{map[string]any{"question": "Which?", "header": "Pick", "options": []any{
				map[string]any{"label": "A", "description": "a"}, map[string]any{"label": "B", "description": "b"}}}}}), nil
		}
		return say("ok")
	})
	sid := w.session(interactive)
	w.srv.shells.AgentEnded(sid, "done")
	w.clock.Advance(wakeGather)
	wake := w.wakes(sid)[0].ID
	first := w.mustSubmit(sid, "first", interactive)
	second := w.mustSubmit(sid, "second", interactive)
	eventually(t, "prompts launched", func() bool { return w.srv.executor.Tracked(first) && w.srv.executor.Tracked(second) })
	state := func(id string) core.TaskState {
		k, err := w.srv.Store.GetTask(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		return k.State
	}
	if state(first) != core.TaskAccepted || state(second) != core.TaskAccepted {
		t.Fatalf("a prompt did not wait: %s %s", state(first), state(second))
	}
	cancel := func(id string) {
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/tasks/"+id+"/cancel", nil))
		if rec.Code != http.StatusOK {
			t.Fatal(rec.Body)
		}
	}
	cancel(first) // behind the wake: the one after it still waits
	eventually(t, "cancelled prompt gone", func() bool { return !w.srv.executor.Tracked(first) })
	if state(first) != core.TaskCancelled || state(second) != core.TaskAccepted {
		t.Fatalf("after the cancel: %s %s", state(first), state(second))
	}
	close(step)
	if k := waitTask(t, w.srv, second); k.State != core.TaskCompleted {
		t.Fatalf("prompt: %s %s", k.State, k.Error)
	}
	if state(wake) != core.TaskWaitingApproval {
		t.Fatalf("wake: %s", state(wake))
	}
	cancel(wake)
	w.quiet(sid)
	if state(wake) != core.TaskCancelled {
		t.Fatalf("wake: %s", state(wake))
	}
}

// S065-8, S065-13: matches wake the session, but do not keep a turn from
// ending; a watched command keeps the daemon up.
func TestWakeForMatchingOutput(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "go")
	var got atomic.Value
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		switch last := lastMessage(req); {
		case last == "start it":
			return bashCall("c1", "while [ ! -e "+filepath.ToSlash(gate)+" ]; do echo ready; sleep 0.01; done; touch go.done; sleep 600",
				map[string]any{"run_in_background": true, "notify_on": "^ready$"}), nil
		case strings.Contains(last, core.WakeOutputInput):
			got.Store(last)
		}
		return say("ok")
	})
	id := w.mustSubmit("", "start it", interactive)
	k := waitTask(t, w.srv, id) // ends although the command keeps matching
	w.quiet(k.SessionID)
	// Only then the end: the turn may have read every line printed so far. A
	// wake alone does not show a new line: one scheduled for a line that the
	// turn then read stays scheduled, and starts nothing.
	eventually(t, "a line for the wake", func() bool {
		return w.srv.turns.pending() == 1 && w.srv.shells.PendingWake(k.SessionID) == core.WakeOutput
	})
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	sess, err := w.srv.Store.GetSession(context.Background(), k.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	// In the project: auto mode lets a command write nowhere else.
	project, err := w.srv.executor.workspace(sess)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the last line", func() bool { _, err := os.Stat(filepath.Join(project, "workspace", "go.done")); return err == nil })
	w.clock.Advance(wakeGather)
	wakes := w.wakes(k.SessionID)
	if len(wakes) != 1 || wakes[0].Metadata[core.MetaWake] != core.WakeOutput {
		t.Fatalf("wakes: %+v", wakes)
	}
	waitTask(t, w.srv, wakes[0].ID)
	w.quiet(k.SessionID)
	if s, _ := got.Load().(string); !strings.Contains(s, "| ready") {
		t.Fatalf("the wake did not get the lines: %q", s)
	}
	w.clock.Advance(time.Hour)
	w.quiet(k.SessionID)
	if w.srv.turns.pending() != 0 || w.srv.IdleFor() != 0 {
		t.Fatalf("a watched command must keep the daemon up: idle %v", w.srv.IdleFor())
	}
	if _, shells := w.srv.Activity(); shells != 1 {
		t.Fatalf("a handover must wait for it: %d shells", shells)
	}
}
