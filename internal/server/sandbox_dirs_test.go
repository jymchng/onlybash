package server

import (
	"context"
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// A conversation keeps the sandbox chosen for a folder when it goes on in
// another one, and so does what it starts.
func TestSandboxFollowsTheConversation(t *testing.T) {
	h := newDefsHarness(t)
	ctx, other := context.Background(), t.TempDir()
	if err := h.srv.Store.CreateTask(ctx, &core.Task{ID: "tsk_first", SessionID: "ses_x", Metadata: map[string]string{ProjectDirKey: h.project}}); err != nil {
		t.Fatal(err)
	}
	next := func() *core.Task {
		k := &core.Task{ID: "tsk_next", SessionID: "ses_x", Metadata: map[string]string{ProjectDirKey: other}}
		if err := h.srv.executor.keepSandboxDirs(ctx, k); err != nil {
			t.Fatal(err)
		}
		return k
	}
	confined := func(k *core.Task) bool {
		ex, _, err := h.srv.executor.executorFor(ctx, &core.Agent{}, t.TempDir(), core.PermAuto, nil, sandboxDirs(k), nil, asked{}, false)
		if err != nil {
			return true // there is no sandbox here, and nothing runs
		}
		defer func() { _ = ex.Close() }()
		_, plain := ex.(*sandbox.Local)
		return !plain
	}
	h.srv.sandboxProber = sandbox.NewProber(sandbox.HelperCommand())
	if k := next(); len(sandboxDirs(k)) != 1 || confined(k) {
		t.Errorf("nothing was chosen: %q", sandboxDirs(k))
	}
	if err := config.SetSandboxChoice(h.project, config.SandboxAsk); err != nil {
		t.Fatal(err)
	}
	k := next()
	if got := sandboxDirs(k); !slices.Equal(got, []string{other, h.project}) || !confined(k) {
		t.Errorf("after the move: %q", got)
	}
	meta := map[string]string{ProjectDirKey: t.TempDir()}
	inheritRestrictions(meta, k)
	if !confined(&core.Task{Metadata: meta}) {
		t.Errorf("a subagent is outside: %v", meta)
	}
}
