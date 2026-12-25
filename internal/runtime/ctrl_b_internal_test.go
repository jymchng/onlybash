package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/sandbox"
)

// timedExec works until its limit, as the real executors do.
type timedExec struct{ sandbox.Executor }

func (timedExec) Exec(ctx context.Context, req sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	select {
	case <-time.After(req.Timeout):
		return &sandbox.ExecResult{TimedOut: true, ExitCode: -1}, nil
	case <-ctx.Done():
		return &sandbox.ExecResult{ExitCode: -1}, nil
	}
}

// A command that the person moved to the background (ctrl+b) goes on past the
// timeout that it had while the turn waited.
func TestMovedCommandOutlivesItsTimeout(t *testing.T) {
	t.Parallel()
	cfg := mainConversation()
	defer cfg.Shells.Close()
	cfg.Executor = timedExec{}
	const limit = 500 * time.Millisecond
	done := make(chan toolResult, 1)
	go func() {
		done <- NewEngine(Options{}).runShell(context.Background(), cfg, sandbox.ExecRequest{Command: "make", Timeout: limit}, "", false, limit, "")
	}()
	for cfg.Shells.Background(cfg.Task.ID) == 0 {
		select {
		case res := <-done:
			t.Fatalf("it ended before it was moved: %+v", res)
		case <-time.After(time.Millisecond):
		}
	}
	id, _ := (<-done).Data["shell_id"].(string)
	cfg.Shells.wait(context.Background(), id, 2*limit)
	if info, ok := cfg.Shells.Get(id); !ok || info.State != ShellRunning {
		t.Errorf("after its old timeout: %+v", info)
	}
}
