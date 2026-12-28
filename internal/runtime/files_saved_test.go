package runtime_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// saving is a snapshot of the project's files that takes a while.
func saving(cfg *runtime.Config) (saved *atomic.Bool) {
	saved = new(atomic.Bool)
	done := make(chan struct{})
	time.AfterFunc(200*time.Millisecond, func() { saved.Store(true); close(done) })
	cfg.FilesSaved = func() { <-done }
	return saved
}

// No tool runs before the project's files are saved, also not one of several
// that run side by side (card #471).
func TestToolCallsWaitForTheFiles(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, toolTurn(bashCall("1", "cat a"), bashCall("2", "cat b"), bashCall("3", "touch c")), textTurn("done", model.Usage{}))
	var early atomic.Int32
	saved := saving(&run.cfg)
	run.cfg.Executor = &slowExecutor{started: func() {
		if !saved.Load() {
			early.Add(1)
		}
	}}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if n := early.Load(); n != 0 || !saved.Load() {
		t.Errorf("%d calls ran before the files were saved (%v)", n, saved.Load())
	}
}

// The call that a hook had put off is made before the model is asked: it
// waits too, and so does its hook.
func TestADeferredCallWaitsForTheFiles(t *testing.T) {
	d := newDeferring(t, toolTurn(call("c1", "bash", map[string]any{"command": "touch a"})), done())
	if data, err := d.run("go"); err != nil || !d.waits(data) {
		t.Fatalf("%v %v", data, err)
	}
	d.say = hooks.Outcome{Decision: hooks.Allow}
	saved := saving(&d.tr.cfg)
	hook, early := d.h.on[hooks.PreToolUse], false
	d.h.on[hooks.PreToolUse] = func(r hooks.Request) hooks.Outcome {
		early = early || !saved.Load()
		return hook(r)
	}
	if _, err := d.run(""); err != nil || ran(d.tr) != 1 || early {
		t.Errorf("%v, ran %d, before the files were saved: %v", err, ran(d.tr), early)
	}
}
