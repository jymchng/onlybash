package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func (tr *testRun) deltaText() (string, int) {
	tr.eventsM.Lock()
	defer tr.eventsM.Unlock()
	var b strings.Builder
	n := 0
	for _, e := range tr.events {
		switch e.Type {
		case "model.delta":
			s, _ := e.Data["text"].(string)
			b.WriteString(s)
			n++
		case "model.restart":
			b.Reset()
		}
	}
	return b.String(), n
}

// PRD-005: a streaming provider's text reaches the event stream while the
// model call is still running, and the deltas add up to the answer.
func TestStreamedDeltasArriveBeforeTheCallReturns(t *testing.T) {
	t.Parallel()
	answer := strings.Repeat("streamed text ✓ ", 30) // 480 bytes, multibyte runes
	fake := model.NewFake([]model.FakeTurn{{Text: answer}})
	fake.StreamChunk = 7
	run := newTestRun(t)
	run.cfg.Provider = fake
	var duringCall string
	fake.AfterStream = func() { duringCall, _ = run.deltaText() }
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != strings.TrimSpace(answer) && res.Output != answer {
		t.Fatalf("output %q", res.Output)
	}
	// Up to one coalescing window may still be pending when the call
	// returns; everything before it must already be out.
	if len(duringCall) < len(answer)-96 {
		t.Fatalf("only %d of %d bytes were emitted before the call returned", len(duringCall), len(answer))
	}
	got, n := run.deltaText()
	if got != answer {
		t.Fatalf("deltas add up to %q, want %q", got, answer)
	}
	// Coalesced: far fewer events than the 69 provider chunks.
	if n > len(answer)/96+2 {
		t.Fatalf("%d model.delta events for %d bytes; not coalesced", n, len(answer))
	}
}

// A provider without streaming still gets its text as model.delta events.
func TestNonStreamingProviderStillEmitsDeltas(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("plain answer", model.Usage{InputTokens: 1, OutputTokens: 1}))
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if got, _ := run.deltaText(); got != "plain answer" {
		t.Fatalf("deltas %q", got)
	}
}

// restartingProvider streams a partial answer, withdraws it as a retrying
// provider does, then streams the full one.
type restartingProvider struct{ final string }

func (restartingProvider) Name() string { return "restarting" }
func (p restartingProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	return p.CompleteStream(ctx, req, model.StreamHandler{})
}
func (p restartingProvider) CompleteStream(_ context.Context, req model.Request, h model.StreamHandler) (*model.Response, error) {
	if h.Text != nil {
		h.Text(strings.Repeat("lost ", 40)) // > 96 bytes: emitted at once
		h.Restart()
		h.Text(p.final)
	}
	return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: p.final}, StopReason: "end_turn", Model: req.Model}, nil
}

func TestStreamRestartWithdrawsText(t *testing.T) {
	t.Parallel()
	run := newTestRun(t)
	run.cfg.Provider = restartingProvider{final: "the real answer"}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if !run.hasEvent("model.restart") {
		t.Fatalf("no model.restart: %v", run.eventTypes())
	}
	if got, _ := run.deltaText(); got != "the real answer" {
		t.Fatalf("after restart deltas add up to %q", got)
	}
	if run.cfg.Task.State != core.TaskCompleted {
		t.Fatalf("state %s", run.cfg.Task.State)
	}
}

// stoppedProvider is stopped by the person in the middle of its answer.
type stoppedProvider struct{ stop context.CancelFunc }

func (stoppedProvider) Name() string { return "stopped" }
func (p stoppedProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	return p.CompleteStream(ctx, req, model.StreamHandler{})
}
func (p stoppedProvider) CompleteStream(ctx context.Context, _ model.Request, h model.StreamHandler) (*model.Response, error) {
	h.Text("the first half")
	p.stop()
	return nil, ctx.Err()
}

// Card #391: what an answer had said before the person stopped it stays in
// the conversation.
func TestStoppedAnswerIsKept(t *testing.T) {
	t.Parallel()
	run := newTestRun(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	run.cfg.Provider = stoppedProvider{stop}
	if _, err := run.engine.Run(ctx, run.cfg); err == nil {
		t.Fatal("not stopped")
	}
	tr := runtime.NewTranscript(run.cfg.TranscriptPath)
	if err := tr.Load(); err != nil {
		t.Fatal(err)
	}
	entries := tr.Entries()
	if last := entries[len(entries)-1]; last.Role != model.RoleAssistant || last.Content != "the first half" || !last.Stopped {
		t.Errorf("%+v", entries)
	}
	if ev := run.eventOfType("task.cancelled"); ev == nil || ev.Data["input_tokens"] == nil {
		t.Errorf("%+v", ev)
	}
}
