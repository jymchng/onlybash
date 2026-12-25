package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// lateExec prints a line and works until end is closed.
type lateExec struct {
	sandbox.Executor
	end   chan struct{}
	limit chan time.Duration // the limit that it was given
}

func (l *lateExec) Exec(ctx context.Context, req sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	l.limit <- req.Timeout
	_, _ = req.Output.Write([]byte("compiling\n"))
	select {
	case <-l.end:
		return &sandbox.ExecResult{Stdout: "compiling\n"}, nil
	case <-ctx.Done():
		return &sandbox.ExecResult{Stdout: "compiling\n", ExitCode: -1}, nil
	}
}

func late(cfg *Config) *lateExec {
	l := &lateExec{end: make(chan struct{}), limit: make(chan time.Duration, 1)}
	cfg.Executor = l
	return l
}

func (l *lateExec) run(ctx context.Context, cfg *Config, args string) toolResult {
	return NewEngine(Options{}).bashTool(cfg, &Workspace{}).exec(ctx, json.RawMessage(args))
}

const oneSecond = `{"command":"make","description":"Build it","timeout_seconds":1}`

func TestCommandGoesOnAtItsLimit(t *testing.T) {
	cfg := mainConversation()
	l := late(cfg)
	res := l.run(context.Background(), cfg, oneSecond)
	text, _ := res.Data["message"].(string)
	id, _ := res.Data["shell_id"].(string)
	if res.IsError || !strings.Contains(text, "did not complete within its 1s timeout and was moved to the background with ID: "+id) || res.Data["output_so_far"] != "compiling\n" {
		t.Fatalf("%+v", res)
	}
	if d := <-l.limit; d < time.Hour {
		t.Errorf("the executor stops it after %s", d)
	}
	if info, _ := cfg.Shells.Get(id); info.State != ShellRunning || !info.Background {
		t.Errorf("%+v", info)
	}
	close(l.end)
	if got := ended(t, cfg, id); !strings.Contains(got, `"Build it"`) || !strings.Contains(got, "completed (exit code 0)") {
		t.Errorf("%q", got)
	}
}

// Without background work it is stopped, as are a skill's commands; stopping
// the turn stops the command.
func TestCommandStopsAtItsLimit(t *testing.T) {
	for name, set := range map[string]func(*Config){
		"turned off": func(*Config) { t.Setenv("ONLYBASH_DISABLE_BACKGROUND_TASKS", "1") },
		"bare":       func(c *Config) { c.Task.Metadata["bare"] = "true" },
	} {
		t.Setenv("ONLYBASH_DISABLE_BACKGROUND_TASKS", "")
		cfg := mainConversation()
		set(cfg)
		if res := late(cfg).run(context.Background(), cfg, oneSecond); res.Data["timed_out"] != true || len(cfg.Shells.List("ses")) != 0 {
			t.Errorf("%s: %+v", name, res)
		}
	}
	t.Setenv("ONLYBASH_DISABLE_BACKGROUND_TASKS", "")
	cfg := mainConversation()
	late(cfg)
	res := NewEngine(Options{}).runCommand(context.Background(), cfg, &Workspace{}, sandbox.ExecRequest{Command: "x"}, "", nil, shellLimits{foreground: time.Millisecond})
	if res.Data["timed_out"] != true || len(cfg.Shells.List("ses")) != 0 {
		t.Errorf("a skill's command: %+v", res)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if res := late(cfg).run(ctx, cfg, oneSecond); !res.IsError || len(cfg.Shells.List("ses")) != 0 {
		t.Errorf("turn stopped: %+v", res)
	}
}

func TestLimitsOfCommands(t *testing.T) {
	const minute = time.Minute
	for _, c := range []struct {
		name, meta, parent string
		env                [3]string // default, most, early
		asked              time.Duration
		moved, started     time.Duration
		early              time.Duration
	}{
		{name: "a person's", meta: "interactive", env: [3]string{"", "", "500"}, asked: 3 * minute, early: 2 * time.Second},
		{name: "a person's subagent", meta: "prompt_user", parent: "tsk_0", env: [3]string{"", "", "5000"}, moved: 30 * minute},
		{name: "unattended", moved: 30 * minute, started: 30 * minute},
		{name: "one prompt", meta: OnePromptKey, moved: 10 * minute, started: 10 * minute},
		{name: "asked", asked: 50 * minute, moved: 48 * minute, started: 50 * minute},
		{name: "asked for too much", asked: 500 * minute, moved: 120 * minute, started: 120 * minute},
		{name: "lower values", env: [3]string{"60000", "60000", ""}, moved: 30 * minute, started: 30 * minute},
		{name: "raised", env: [3]string{"2400000", "10800000", ""}, asked: 500 * minute, moved: 180 * minute, started: 180 * minute},
		{name: "raised default", env: [3]string{"2400000", "", ""}, moved: 40 * minute, started: 40 * minute},
	} {
		for i, k := range []string{"BASH_DEFAULT_TIMEOUT_MS", "BASH_MAX_TIMEOUT_MS", autoBackgroundKey} {
			t.Setenv(k, c.env[i])
		}
		cfg := mainConversation()
		cfg.Task.ParentTaskID, cfg.Task.Metadata = c.parent, map[string]string{c.meta: "true"}
		got := limitsFor(cfg, 2*minute, c.asked)
		if want := (shellLimits{foreground: 2 * minute, moves: true, early: c.early, moved: c.moved, started: c.started}); got != want {
			t.Errorf("%s: %+v, want %+v", c.name, got, want)
		}
	}
}

// Print mode and subagents wait for a command that ran past its limit, and
// hear when it is stopped at the next one.
func TestWaitForCommandAfterItsLimit(t *testing.T) {
	for name, limit := range map[string]time.Duration{"ends": 0, "overdue": 50 * time.Millisecond} {
		r := NewShells()
		l := &lateExec{end: make(chan struct{}), limit: make(chan time.Duration, 1)}
		sh := r.start("ses", "tsk", "c1", "Build it", l, sandbox.ExecRequest{Command: "make"}, false, "", 0)
		if r.WaitAgents(context.Background(), "ses") {
			t.Fatal("waited for a command of the turn")
		}
		if !r.overtime(sh, limit) || r.overtime(sh, limit) || r.Awaited("ses") != 1 {
			t.Fatal("not moved once")
		}
		want := "completed (exit code 0)"
		if limit > 0 {
			want = "was stopped after reaching its background time limit"
		} else {
			time.AfterFunc(20*time.Millisecond, func() { close(l.end) })
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		if !r.WaitAgents(ctx, "ses") {
			t.Errorf("%s: did not wait", name)
		}
		if n := r.takeNotices("ses", "", false); len(n.texts) != 1 || !strings.Contains(n.texts[0], want) || limit > 0 && n.rows[0] != (core.Notice{Text: `Background command "Build it" reached its time limit`, State: "stopped"}) {
			t.Errorf("%s: %+v", name, n)
		}
		if r.WaitAgents(ctx, "ses") {
			t.Errorf("%s: waited again", name)
		}
		cancel()
	}
}
