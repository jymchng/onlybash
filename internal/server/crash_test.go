//go:build unix

package server

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// panicOnce panics in its first model call, with private text.
type panicOnce struct {
	*model.Fake
	done bool
}

func (p *panicOnce) Complete(ctx context.Context, r model.Request) (*model.Response, error) {
	if !p.done {
		p.done = true
		panic("my prompt sk-fake")
	}
	return p.Fake.Complete(ctx, r)
}

func (p *panicOnce) CompleteStream(ctx context.Context, r model.Request, h model.StreamHandler) (*model.Response, error) {
	if !p.done {
		return p.Complete(ctx, r)
	}
	return p.Fake.CompleteStream(ctx, r, h)
}

func wantCrashLog(t *testing.T, dir, message string) {
	t.Helper()
	logs, _ := filepath.Glob(filepath.Join(dir, "crash-*.log"))
	if len(logs) != 1 || !strings.Contains(message, logs[0]) {
		t.Fatalf("logs %q, message %q", logs, message)
	}
	b, _ := os.ReadFile(logs[0])
	if strings.Contains(string(b), "sk-fake") || strings.Contains(message, "sk-fake") || !strings.Contains(string(b), "goroutine ") {
		t.Fatalf("message %q, log:\n%s", message, b)
	}
}

func TestPanicInARunFailsOnlyThatTurn(t *testing.T) {
	dir := t.TempDir()
	p := &panicOnce{Fake: answers(1)}
	srv := crashServer(t, dir, p, func(o *Options) { o.Crashes = &crash.Log{Dir: filepath.Join(dir, "crashes")} })
	crashSeed(t, srv)
	crashTask(t, srv, "tsk_boom", "hi")
	if err := srv.executor.Run(context.Background(), "tsk_boom"); err != nil {
		t.Fatal(err)
	}
	got := waitTask(t, srv, "tsk_boom")
	if got.State != core.TaskFailed || !strings.Contains(got.Error, core.InterruptedNext) {
		t.Fatalf("%s %q", got.State, got.Error)
	}
	wantCrashLog(t, filepath.Join(dir, "crashes"), got.Error)
	crashTurn(t, srv, p.Fake, "tsk_next")
}

// TestCrashEndsTheStreamOfTheInterruptedTurn follows a turn over a crash whose
// last events were lost.
func TestCrashEndsTheStreamOfTheInterruptedTurn(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	mem, err := store.OpenMemoryFileWithSessionLogs(state, filepath.Join(dir, "sessions"), store.DefaultDeltaBytes)
	if err != nil {
		t.Fatal(err)
	}
	now := core.Now()
	for _, err := range []error{
		mem.CreateAgent(context.Background(), &core.Agent{ID: "agt_test", Name: "t", Model: "fake-1", Provider: "fake",
			Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(),
			Sandbox: core.SandboxConfig{Executor: "local", AllowHostFS: true}, Version: 1, CreatedAt: now, UpdatedAt: now}),
		mem.CreateSession(context.Background(), &core.Session{ID: crashSession, AgentID: "agt_test", Runtime: core.RuntimeFreehand,
			Model: "fake-1", Provider: "fake", Status: core.SessionRunning, Version: 1, CreatedAt: now, UpdatedAt: now}),
		mem.CreateTask(context.Background(), &core.Task{ID: "tsk_cut", AgentID: "agt_test", SessionID: crashSession, State: core.TaskRunning, CreatedAt: now, Version: 1}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	put(t, mem, "tsk_cut", runStarted, started("c1", "make"))
	if err := mem.Save(); err != nil {
		t.Fatal(err)
	}

	p := answers(1)
	srv := crashServer(t, dir, p, func(o *Options) { o.Interrupted, o.InterruptedLog = "The daemon crashed.", "/x.log" })
	h := httptest.NewServer(srv.API.Handler())
	defer h.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = client.New(h.URL).FollowEvents(ctx, "tsk_cut", 40, nil)
	if err == nil || err.Error() != "The daemon crashed. "+core.InterruptedNext+" Log: /x.log" {
		t.Fatal(err)
	}
	if n := len(p.Requests()); n != 0 {
		t.Fatalf("the turn was started again: %d model requests", n)
	}
	if got := waitTask(t, srv, "tsk_cut"); got.State != core.TaskFailed || !strings.Contains(got.Error, "/x.log") {
		t.Fatalf("%s %q", got.State, got.Error)
	}
	// The model still learns about the call it does not remember.
	crashTurn(t, srv, p, "tsk_after")
	msgs := p.Requests()[0].Messages
	wantIn(t, msgs[len(msgs)-2].Content, "stopped without warning", "make")
}
