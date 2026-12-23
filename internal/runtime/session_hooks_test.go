package runtime_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Automatic compaction runs PreCompact and SessionStart(compact); blocked, it
// is skipped and the turn goes on, and an overflow keeps its own error.
func TestAutoCompactHooks(t *testing.T) {
	t.Parallel()
	turns := func(summary bool) []*model.Response {
		out := []*model.Response{toolTurn(call("c1", "transcript", map[string]any{"action": "append", "content": "note"}))}
		if summary {
			out = append(out, textTurn(summaryReply, model.Usage{InputTokens: 900}))
		}
		return append(out, textTurn("done", model.Usage{}))
	}
	block := says(hooks.Outcome{Decision: hooks.Block, Reason: "not now"})

	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{
		hooks.PreCompact:   says(hooks.Outcome{Context: []string{"keep the ids", strings.Repeat("x", 10_001)}}),
		hooks.SessionStart: says(hooks.Outcome{Context: []string{"on call: Ann"}}),
	}}
	run := newTestRun(t, turns(true)...)
	run.cfg.AutoCompactTokens, run.cfg.Hooks = 100, h
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	reqs := run.script.requests
	if p := lastUser(reqs[1]); !strings.Contains(p, "keep the ids") || !strings.Contains(p, "x\n[cut]") {
		t.Error("the hook's instructions did not reach the summary")
	}
	if p := lastUser(reqs[2]); !strings.Contains(p, "halfway") || !strings.Contains(p, "on call: Ann") {
		t.Errorf("after: %q", p)
	}
	if len(h.reqs) != 2 || h.reqs[0].Kind != "auto" || h.reqs[1].Kind != "compact" {
		t.Errorf("hooks ran: %+v", h.reqs)
	}

	h = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreCompact: block}}
	run = newTestRun(t, turns(false)...)
	run.cfg.AutoCompactTokens, run.cfg.Hooks = 100, h
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil || res.Output != "done" || run.eventOfType("context.compacted") != nil {
		t.Fatalf("blocked: %v %+v", err, res)
	}

	run = newTestRun(t)
	run.cfg.Prompt, run.cfg.Hooks = strings.Repeat("do the thing ", 200), h
	run.cfg.Provider = providerFunc(func(context.Context, model.Request) (*model.Response, error) {
		return nil, errors.New(`openai: HTTP 400: {"error":{"code":"context_length_exceeded"}}`)
	})
	if _, err := run.engine.Run(context.Background(), run.cfg); err == nil || !strings.Contains(err.Error(), "context_length_exceeded") {
		t.Errorf("overflow, blocked: %v", err)
	}
}

func TestResumeTellsTheHookAboutTheConversation(t *testing.T) {
	t.Parallel()
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.SessionStart: says(hooks.Outcome{})}}
	run := newTestRun(t, done(), done())
	run.cfg.Hooks, run.cfg.SessionStart = h, runtime.StartStartup
	for _, src := range []string{runtime.StartStartup, runtime.StartResume, ""} {
		run.cfg.SessionStart = src
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil && src != "" {
			t.Fatal(err)
		}
	}
	if len(h.reqs) != 2 || h.reqs[0].ContextTokens != 0 || h.reqs[1].Kind != "resume" || h.reqs[1].ContextTokens == 0 {
		t.Errorf("hooks ran: %+v", h.reqs)
	}
}
