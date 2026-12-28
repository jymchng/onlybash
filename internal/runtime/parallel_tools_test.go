package runtime_test

import (
	"context"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// slowExecutor takes delay per command, echoes it, and records how many ran
// at once and in which order they started and ended.
type slowExecutor struct {
	delay   time.Duration
	started func() // called as each command starts, when set
	mu      sync.Mutex
	running int
	most    int
	log     []string
}

func (s *slowExecutor) Name() string { return "slow" }

func (s *slowExecutor) Exec(ctx context.Context, req sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	s.mu.Lock()
	s.running++
	s.most = max(s.most, s.running)
	s.log = append(s.log, "start "+req.Command)
	s.mu.Unlock()
	if s.started != nil {
		s.started()
	}
	select {
	case <-time.After(s.delay):
	case <-ctx.Done():
	}
	s.mu.Lock()
	s.running--
	s.log = append(s.log, "end "+req.Command)
	s.mu.Unlock()
	return &sandbox.ExecResult{Stdout: req.Command}, nil
}

func (s *slowExecutor) WriteFile(context.Context, string, []byte) error  { return nil }
func (s *slowExecutor) Close() error                                     { return nil }
func (s *slowExecutor) ReadFile(context.Context, string) ([]byte, error) { return nil, nil }

func bashCall(id, cmd string) model.ToolCall {
	return call(id, "bash", map[string]any{"command": cmd})
}

// S47-1: six read-only commands in one turn run together; results keep call
// order.
func TestReadOnlyCallsRunTogether(t *testing.T) {
	t.Parallel()
	var calls []model.ToolCall
	for _, f := range []string{"a", "b", "c", "d", "e", "f"} {
		calls = append(calls, bashCall("c"+f, "cat "+f+".txt"))
	}
	run := newTestRun(t, toolTurn(calls...), textTurn("done", model.Usage{}))
	// No command ends before all six have started.
	var waiting sync.WaitGroup
	waiting.Add(len(calls))
	all := make(chan struct{})
	go func() { waiting.Wait(); close(all) }()
	ex := &slowExecutor{started: func() {
		waiting.Done()
		select {
		case <-all:
		case <-time.After(20 * time.Second): // they do not run together
		}
	}}
	run.cfg.Executor = ex
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if ex.most != len(calls) {
		t.Fatalf("at most %d ran at once", ex.most)
	}
	res := toolResults(run.script.requests[1])
	for i, f := range []string{"a", "b", "c", "d", "e", "f"} {
		if !strings.Contains(res[i], "cat "+f+".txt") {
			t.Fatalf("result %d out of order: %s", i, res[i])
		}
	}
}

// S47-2/S47-3: a command that may change something is a barrier.
func TestWritesAreBarriers(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(bashCall("1", "cat a"), bashCall("2", "touch b"), bashCall("3", "cat c"), bashCall("4", "cat d")),
		textTurn("done", model.Usage{}),
	)
	// The two reads at the end wait for each other, however slow the machine.
	var calls atomic.Int32
	both := make(chan struct{})
	ex := &slowExecutor{delay: 60 * time.Millisecond, started: func() {
		switch calls.Add(1) {
		case 3:
			select {
			case <-both:
			case <-time.After(20 * time.Second): // they do not run together
			}
		case 4:
			close(both)
		}
	}}
	run.cfg.Executor = ex
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(ex.log, ",")
	if !strings.HasPrefix(got, "start cat a,end cat a,start touch b,end touch b,start cat") {
		t.Fatalf("order: %s", got)
	}
	if ex.most != 2 {
		t.Fatalf("the trailing reads did not overlap: most %d (%s)", ex.most, got)
	}
}

// S47-6: ONLYBASH_MAX_TOOL_USE_CONCURRENCY=1 runs everything in order.
func TestToolConcurrencyOne(t *testing.T) {
	t.Setenv("ONLYBASH_TOOL_CONCURRENCY", "4") // the older name counts less
	t.Setenv("ONLYBASH_MAX_TOOL_USE_CONCURRENCY", "1")
	run := newTestRun(t, toolTurn(bashCall("1", "cat a"), bashCall("2", "cat b")), textTurn("done", model.Usage{}))
	ex := &slowExecutor{delay: 20 * time.Millisecond}
	run.cfg.Executor = ex
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if ex.most != 1 {
		t.Fatalf("ran %d at once", ex.most)
	}
}

// S47-5: cancelling during a group still gives every call one result.
func TestGroupCancelGivesEachCallAResult(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, toolTurn(bashCall("1", "cat a"), bashCall("2", "cat b"), bashCall("3", "cat c")), textTurn("done", model.Usage{}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Cancel once a call runs: a fixed time may end before the first turn.
	run.cfg.Executor = &slowExecutor{delay: 5 * time.Second, started: cancel}
	_, _ = run.engine.Run(ctx, run.cfg)
	data, err := os.ReadFile(run.cfg.TranscriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), `"role": "tool"`); n != 3 {
		t.Fatalf("%d tool results for 3 calls", n)
	}
}
