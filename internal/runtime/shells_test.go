package runtime_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// gatedExec prints a line, then blocks until released or cancelled.
type gatedExec struct {
	release chan struct{}
}

func (g *gatedExec) Name() string { return "gated" }
func (g *gatedExec) Exec(ctx context.Context, req sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	if req.Output != nil {
		_, _ = req.Output.Write([]byte("tick 1\n"))
	}
	select {
	case <-g.release:
		return &sandbox.ExecResult{Stdout: "tick 1\n", ExitCode: 0}, nil
	case <-ctx.Done():
		return &sandbox.ExecResult{Stdout: "tick 1\n", ExitCode: -1}, ctx.Err()
	}
}
func (g *gatedExec) WriteFile(context.Context, string, []byte) error  { return nil }
func (g *gatedExec) ReadFile(context.Context, string) ([]byte, error) { return nil, nil }
func (g *gatedExec) Close() error                                     { return nil }

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

func TestBackgroundShells(t *testing.T) {
	t.Parallel()
	shells := runtime.NewShells()
	defer shells.Close()
	g := &gatedExec{release: make(chan struct{})}

	// Turn 1: the agent starts one shell in the background and one in the
	// foreground, which the user moves to the background (ctrl+b).
	tr := newTestRun(t,
		toolTurn(call("c1", "bash", map[string]any{"command": "serve", "description": "Start the server", "run_in_background": true})),
		toolTurn(call("c2", "bash", map[string]any{"command": "slow build"})),
		textTurn("ok", model.Usage{InputTokens: 10, OutputTokens: 2}),
	)
	tr.cfg.Executor, tr.cfg.Shells = g, shells
	done := make(chan error, 1)
	go func() { _, err := tr.engine.Run(context.Background(), tr.cfg); done <- err }()
	waitFor(t, func() bool { return len(shells.List("ses_test")) == 2 })
	if n := shells.Background(tr.cfg.Task.ID); n != 1 {
		t.Fatalf("backgrounded %d", n)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	res := toolResults(tr.script.requests[2])
	if !strings.Contains(res[0], "Command running in background with ID: sh_") || !strings.Contains(res[1], "manually backgrounded by user") {
		t.Fatalf("results: %v", res)
	}
	list := shells.List("ses_test")
	if list[0].Description != "Start the server" || list[0].State != runtime.ShellRunning || !list[1].Background {
		t.Fatalf("list: %+v", list)
	}
	// The turn does not wait for what a background command says first.
	waitFor(t, func() bool { got, _ := shells.Get(list[0].ID); return got.Output == "tick 1\n" })
	// One is killed, the other completes: the next turn hears of both.
	if _, ok := shells.Kill(list[0].ID); !ok {
		t.Fatal("kill")
	}
	close(g.release)
	waitFor(t, func() bool { s, _ := shells.Get(list[1].ID); return s.State == runtime.ShellCompleted })

	tr2 := newTestRun(t,
		toolTurn(call("c3", "shell_output", map[string]any{"shell_id": list[1].ID}), call("c4", "kill_shell", map[string]any{"shell_id": list[1].ID})),
		textTurn("ok", model.Usage{InputTokens: 10, OutputTokens: 2}),
	)
	tr2.cfg.Executor, tr2.cfg.Shells = g, shells
	if _, err := tr2.engine.Run(context.Background(), tr2.cfg); err != nil {
		t.Fatal(err)
	}
	first := tr2.script.requests[0].Messages
	prompt := first[len(first)-1].Content
	if !strings.Contains(prompt, "<task-notification>") || !strings.Contains(prompt, `"Start the server"`) || !strings.Contains(prompt, "stopped by the user") || !strings.Contains(prompt, `"slow build"`) || !strings.Contains(prompt, "completed (exit code 0)") {
		t.Fatalf("prompt: %s", prompt)
	}
	if got := deref(savedUser(t, tr2).Shown).Notices; len(got) != 2 || got[0].Text != `Task "Start the server" was stopped by the user` || got[1].Text != `Background command "slow build" completed (exit code 0)` {
		t.Errorf("shown as %+v", got)
	}
	res = toolResults(tr2.script.requests[1])
	if !strings.Contains(res[0], `"state":"completed"`) || !strings.Contains(res[0], "tick 1") || !strings.Contains(res[1], "already ended") {
		t.Fatalf("tools: %v", res)
	}
	if n := shells.TakeNotices("ses_test"); len(n) != 0 {
		t.Fatalf("notices repeated: %v", n)
	}
}

func TestShellsNotifyDeliversOnce(t *testing.T) {
	r := runtime.NewShells()
	r.Notify("ses_1", "Background agent \"x\" finished.")
	if got := r.TakeNotices("ses_1"); len(got) != 1 || got[0] != "Background agent \"x\" finished." {
		t.Fatalf("notices: %v", got)
	}
	if got := r.TakeNotices("ses_1"); len(got) != 0 {
		t.Fatalf("delivered twice: %v", got)
	}
}

// Card #411: a command stopped with its turn keeps what it had printed, for
// the model too, and the turn reads as stopped.
func TestStoppedCommandKeepsItsOutput(t *testing.T) {
	t.Parallel()
	tr := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": "echo one; echo two >&2; sleep 30"})))
	ex := sandbox.NewLocal(sandbox.Policy{Workspace: tr.workdir})
	t.Cleanup(func() { _ = ex.Close() })
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	events := tr.cfg.Events
	tr.cfg.Executor, tr.cfg.Shells = ex, runtime.NewShells()
	tr.cfg.Events = func(ev core.Event) {
		if events != nil {
			events(ev)
		}
		if ev.Type == "tool.output" {
			stop()
		}
	}
	if _, err := tr.engine.Run(ctx, tr.cfg); err == nil {
		t.Fatal("not stopped")
	}
	saved := runtime.NewTranscript(tr.cfg.TranscriptPath)
	if err := saved.Load(); err != nil {
		t.Fatal(err)
	}
	entries := saved.Entries()
	last := entries[len(entries)-1]
	if last.Role != model.RoleTool || !last.Stopped || !strings.Contains(last.Content, `"error":"command interrupted"`) ||
		!strings.Contains(last.Content, `"stdout":"one\n"`) || !strings.Contains(last.Content, `"stderr":"two\n"`) {
		t.Errorf("%+v", last)
	}
	for _, e := range entries[:len(entries)-1] {
		if e.Stopped {
			t.Errorf("also stopped: %+v", e)
		}
	}
}

// Card #427: what is no shell goes to StopAgent, whose refusal the model reads.
func TestKillShellStopsASubagent(t *testing.T) {
	t.Parallel()
	tr := newTestRun(t, toolTurn(call("c1", "kill_shell", map[string]any{"shell_id": "explorer"}), call("c2", "kill_shell", map[string]any{"shell_id": "tsk_x"})), textTurn("ok", model.Usage{}))
	tr.cfg.Shells = runtime.NewShells()
	tr.cfg.StopAgent = func(_ context.Context, ref string) (string, error) {
		if ref != "explorer" {
			return "", errors.New("it is no running subagent that you started")
		}
		return "tsk_1 (explorer)", nil
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if res := toolResults(tr.script.requests[1]); !strings.Contains(res[0], "Stopped the subagent tsk_1 (explorer).") || !strings.Contains(res[1], "no running subagent that you started") {
		t.Errorf("%v", res)
	}
}
