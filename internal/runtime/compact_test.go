package runtime_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

const summaryReply = "<analysis>went through it</analysis>\n<summary>1. Primary Request: do the thing\n8. Current Work: halfway</summary>"

func TestAutoCompactAtThreshold(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "transcript", map[string]any{"action": "append", "content": "note"})), // 120 tokens of context
		textTurn(summaryReply, model.Usage{InputTokens: 900}),                                     // the compaction call
		textTurn("done", model.Usage{}),
	)
	run.cfg.AutoCompactTokens = 100
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil || res.Output != "done" {
		t.Fatalf("Run: %v %+v", err, res)
	}
	reqs := run.script.requests
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3", len(reqs))
	}
	if c := reqs[1]; len(c.Tools) != 0 || !strings.Contains(c.Messages[0].Content, "<conversation>") || !strings.Contains(c.Messages[0].Content, "do the thing") {
		t.Fatalf("second request is not the compaction: %+v", c)
	}
	after := reqs[2].Messages
	if len(after) != 1 || !strings.HasPrefix(after[0].Content, "This session is being continued") ||
		!strings.Contains(after[0].Content, "Current Work: halfway") || strings.Contains(after[0].Content, "went through it") ||
		!strings.Contains(after[0].Content, "Continue the conversation from where it left off") {
		t.Fatalf("turn after compaction starts from %+v", after)
	}
	ev := run.eventOfType("context.compacted")
	if ev == nil || ev.Data["trigger"] != "auto" || ev.Data["tokens_before"] != 900 {
		t.Fatalf("context.compacted = %+v", ev)
	}
	usage := run.eventOfType("context.usage")
	if usage == nil {
		t.Fatal("no context.usage event")
	}
	// Whose cache the numbers are about: /model and /effort ask by it.
	if usage.Data["model"] != run.cfg.Agent.Model || usage.Data["provider"] != run.cfg.Agent.Provider || usage.Data["effort"] != "" || usage.Data["effort_refused"] != nil {
		t.Errorf("context.usage = %+v", usage.Data)
	}
}

// A request that fills the cache is as large as one that reads it.
func TestCacheWritesCountAsContext(t *testing.T) {
	t.Parallel()
	first := toolTurn(call("c1", "transcript", map[string]any{"action": "append", "content": "note"}))
	first.Usage = model.Usage{InputTokens: 4, OutputTokens: 6, CacheRead: 90, CacheWrite: 900}
	run := newTestRun(t, first,
		textTurn("<summary>Current Work: halfway</summary>", model.Usage{InputTokens: 1, OutputTokens: 5, CacheWrite: 950}),
		textTurn("done", model.Usage{InputTokens: 10, OutputTokens: 1}))
	run.cfg.AutoCompactTokens = 500
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if u := run.eventOfType("context.usage"); u == nil || u.Data["context_tokens"] != 1000 {
		t.Errorf("context.usage = %+v, want 1000 tokens", u)
	}
	if ev := run.eventOfType("context.compacted"); ev == nil || ev.Data["tokens_before"] != 951 {
		t.Errorf("not compacted, or from another size: %+v", ev)
	}
}

func TestAutoCompactOffBelowThreshold(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "transcript", map[string]any{"action": "append", "content": "note"})),
		textTurn("done", model.Usage{}),
	)
	run.cfg.AutoCompactTokens = 0
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if run.eventOfType("context.compacting") != nil {
		t.Fatal("compacted with auto-compaction off")
	}
}

func TestOverflowCompactsAndRetries(t *testing.T) {
	t.Parallel()
	run := newTestRun(t)
	run.cfg.Prompt = strings.Repeat("do the thing ", 200) // more than its summary
	calls := 0
	run.cfg.Provider = providerFunc(func(ctx context.Context, req model.Request) (*model.Response, error) {
		calls++
		switch calls {
		case 1:
			return nil, errors.New(`openai: HTTP 400: {"error":{"code":"context_length_exceeded"}}`)
		case 2:
			return textTurn(summaryReply, model.Usage{}), nil
		default:
			if !strings.HasPrefix(req.Messages[0].Content, "This session is being continued") {
				t.Errorf("retry did not use the summary: %+v", req.Messages)
			}
			return textTurn("done", model.Usage{}), nil
		}
	})
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil || res.Output != "done" || calls != 3 {
		t.Fatalf("Run: %v %+v calls=%d", err, res, calls)
	}
	if ev := run.eventOfType("context.compacted"); ev == nil || ev.Data["trigger"] != "overflow" {
		t.Fatalf("context.compacted = %+v", ev)
	}
}

func TestCompactManual(t *testing.T) {
	t.Parallel()
	tr := runtime.NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
	p := &fakeProvider{turns: []*model.Response{textTurn(summaryReply, model.Usage{})}}
	if _, err := runtime.Compact(context.Background(), p.Complete, "m", tr, runtime.CompactManual, ""); !errors.Is(err, runtime.ErrNothingToCompact) {
		t.Fatalf("empty transcript: %v", err)
	}
	tr.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: strings.Repeat("long question ", 2000)})
	tr.Append(runtime.TranscriptEntry{Role: model.RoleAssistant, Content: "answer"})
	res, err := runtime.Compact(context.Background(), p.Complete, "m", tr, runtime.CompactManual, "focus on the API")
	if err != nil {
		t.Fatal(err)
	}
	if res.TokensAfter >= res.TokensBefore || tr.Len() != 1 {
		t.Fatalf("result %+v, entries %d", res, tr.Len())
	}
	if got := p.requests[0]; got.Model != "m" || !strings.Contains(got.Messages[0].Content, "focus on the API") {
		t.Fatalf("request %+v", got)
	}
	if e := tr.Entries()[0]; strings.Contains(e.Content, "Continue the conversation") {
		t.Fatal("a manual compaction must not tell the model to carry on by itself")
	}
}
