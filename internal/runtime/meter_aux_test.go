package runtime_test

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func used(r *model.Response, in, out int64) *model.Response {
	r.Usage = model.Usage{InputTokens: in, OutputTokens: out}
	return r
}

func countEvents(tr *testRun, kind string) (n int) {
	for _, k := range tr.eventTypes() {
		if k == kind {
			n++
		}
	}
	return n
}

// loggingProvider answers with turns in order and logs what it billed.
type loggingProvider struct {
	*fakeProvider
	billed []model.Usage
}

func (p *loggingProvider) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	resp, err := p.fakeProvider.Complete(ctx, req)
	if err == nil {
		p.billed = append(p.billed, resp.Usage)
	}
	return resp, err
}

// The acceptance case: one compaction and one web answer. The reported cost
// is the sum over every provider call.
func TestRunCostCoversAuxiliaryCalls(t *testing.T) {
	t.Parallel()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("some page")) }))
	defer page.Close()
	run := newTestRun(t)
	p := &loggingProvider{fakeProvider: &fakeProvider{turns: []*model.Response{
		used(toolTurn(call("c1", "web_fetch", map[string]any{"url": page.URL, "prompt": "what?"})), 100, 10),
		textTurn("the answer", model.Usage{InputTokens: 2000, OutputTokens: 20}),
		textTurn(summaryReply, model.Usage{InputTokens: 30000, OutputTokens: 300}),
		textTurn("done", model.Usage{InputTokens: 7, OutputTokens: 5}),
	}}}
	run.cfg.Provider = p
	run.cfg.Web = &runtime.WebConfig{AllowHTTP: true}
	run.cfg.AutoCompactTokens = 100
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil || res.Output != "done" {
		t.Fatalf("%v %+v", err, res)
	}
	var want float64
	for _, u := range p.billed {
		want += model.UsageCost(u, run.cfg.Pricing)
	}
	if len(p.billed) != 4 || math.Abs(res.Cost-want) > 1e-12 || res.Usage.InputTokens != 32107 {
		t.Fatalf("cost %v want %v, usage %+v, %d calls", res.Cost, want, res.Usage, len(p.billed))
	}
	if run.hasEvent("context.compacted") != true || run.hasEvent("budget.unpriced") {
		t.Fatalf("events %v", run.eventTypes())
	}
}

// S56-1: an overflow compaction and a summary that is empty are paid for too.
func TestCompactionIsMetered(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		summary string
		event   string
	}{
		"overflow":      {summaryReply, "context.compacted"},
		"empty summary": {"<summary></summary>", "context.compact_failed"},
	} {
		run := newTestRun(t)
		run.cfg.Prompt = strings.Repeat("do the thing ", 200) // more than its summary
		calls := 0
		run.cfg.Provider = providerFunc(func(context.Context, model.Request) (*model.Response, error) {
			calls++
			switch calls {
			case 1:
				return nil, errors.New("context_length_exceeded")
			case 2:
				return textTurn(c.summary, model.Usage{InputTokens: 1000}), nil
			}
			return textTurn("done", model.Usage{InputTokens: 10}), nil
		})
		res, _ := run.engine.Run(context.Background(), run.cfg)
		if !run.hasEvent(c.event) || res == nil || res.Usage.InputTokens < 1000 || res.Cost < 0.003 {
			t.Errorf("%s: %+v events %v", name, res, run.eventTypes())
		}
	}
}

// S56-2: the compaction is kept, and no request follows it.
func TestCompactionOverBudgetEndsRun(t *testing.T) {
	t.Parallel()
	for _, overflow := range []bool{false, true} {
		run := newTestRun(t)
		run.cfg.Execution.MaxBudgetUSD = 0.01
		run.cfg.Prompt = strings.Repeat("do the thing ", 200) // more than its summary
		if !overflow {
			run.cfg.AutoCompactTokens = 1
		}
		calls := 0
		run.cfg.Provider = providerFunc(func(context.Context, model.Request) (*model.Response, error) {
			calls++
			if overflow && calls == 1 {
				return nil, errors.New("context_length_exceeded")
			}
			return textTurn(summaryReply, model.Usage{InputTokens: 1_000_000}), nil
		})
		res, err := run.engine.Run(context.Background(), run.cfg)
		want := 1
		if overflow {
			want = 2
		}
		if !errors.Is(err, runtime.ErrBudgetExceeded) || calls != want || res.Cost != 3 {
			t.Fatalf("overflow %v: err %v, %d calls, %+v", overflow, err, calls, res)
		}
		if ck := run.ckpts.last(); ck == nil || ck.ExecutionState != "budget_exceeded" {
			t.Fatalf("checkpoint %+v", ck)
		}
		tr := runtime.NewTranscript(run.cfg.TranscriptPath)
		if err := tr.Load(); err != nil || tr.Len() != 1 || !strings.Contains(tr.Entries()[0].Content, "halfway") {
			t.Fatalf("the compaction was not kept: %v %+v", err, tr.Entries())
		}
	}
}

// S56-3: the fallback's reply costs what the fallback model costs at
// that time (here always at peak).
func TestFallbackPricedByItsModel(t *testing.T) {
	t.Parallel()
	run := newTestRun(t)
	run.cfg.Agent.Model = "big"
	run.cfg.Task.Metadata = map[string]string{"fallback_model": "small"}
	days, _ := model.ParsePeakDays("")
	run.cfg.PricingFor = func(m string) model.Pricing {
		if m == "small" {
			return model.Pricing{InputPerMTok: 1, Known: true, Peak: &model.PeakPricing{Input: 2, Windows: []model.PeakWindow{{Days: days, From: 0, To: 24 * 60}}}}
		}
		return model.Pricing{InputPerMTok: 100, Known: true}
	}
	run.cfg.Provider = providerFunc(func(_ context.Context, req model.Request) (*model.Response, error) {
		if req.Model == "big" {
			return nil, model.ErrRateLimited
		}
		return textTurn("done", model.Usage{InputTokens: 1_000_000}), nil
	})
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil || res.Cost != 2 {
		t.Fatalf("%v cost %v, want 2", err, res.Cost)
	}
}

// S56-7: a dollar budget without a price.
func TestUnpricedBudget(t *testing.T) {
	t.Parallel()
	turns := func() []*model.Response {
		return []*model.Response{
			used(toolTurn(call("c1", "transcript", map[string]any{"action": "append", "content": "note"})), 10, 1),
			textTurn("done", model.Usage{InputTokens: 10}),
		}
	}
	for name, c := range map[string]struct {
		price  model.Pricing
		budget float64
		events int
	}{
		"no price":            {model.Pricing{}, 5, 1},
		"a price of 0":        {model.Pricing{Known: true}, 5, 0},
		"no price, no budget": {model.Pricing{}, 0, 0},
	} {
		run := newTestRun(t, turns()...)
		run.cfg.Agent.Model = "m1"
		run.cfg.Execution.MaxBudgetUSD = c.budget
		run.cfg.PricingFor = func(string) model.Pricing { return c.price }
		res, err := run.engine.Run(context.Background(), run.cfg)
		if err != nil || res.Output != "done" {
			t.Fatalf("%s: %v %+v", name, err, res)
		}
		if n := countEvents(run, "budget.unpriced"); n != c.events {
			t.Errorf("%s: %d events, want %d", name, n, c.events)
		}
		if ev := run.eventOfType("budget.unpriced"); ev != nil && (ev.Data["model"] != "m1" || ev.Data["max_cost"] != 5.0) {
			t.Errorf("%s: %+v", name, ev.Data)
		}
		msgs := run.script.requests[0].Messages
		reminder := msgs[len(msgs)-1].Reminder
		if got := strings.Contains(reminder, "spend not measured (no price for this model)"); got != (c.events > 0) || got == strings.Contains(reminder, " spend, ") {
			t.Errorf("%s: reminder %q", name, reminder)
		}
	}
}

// A goal check's cost and tokens never come from the model's own JSON.
func TestGoalCheckIgnoresClaimedCost(t *testing.T) {
	t.Parallel()
	tr := runtime.NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
	tr.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: "x"})
	p := &fakeProvider{turns: []*model.Response{textTurn(`{"met":true,"reason":"ok","tokens":1,"cost_usd":99}`, model.Usage{InputTokens: 40, OutputTokens: 2})}}
	res, err := runtime.CheckGoal(context.Background(), p.Complete, "m", tr, "goal")
	if err != nil || !res.Met || res.Tokens != 42 || res.CostUSD != nil {
		t.Fatalf("%v %+v", err, res)
	}
}

// S56-9: the call does not run, and the model is told why; a complete call in
// the same reply does.
func TestCutOffCallDoesNotRun(t *testing.T) {
	t.Parallel()
	for _, args := range []string{`{"command":"rm -rf /tmp/x`, ``} {
		reply := toolTurn(call("c0", "bash", map[string]any{"command": "echo whole"}), model.ToolCall{ID: "c1", Name: "bash", Arguments: args})
		reply.StopReason = model.StopMaxTokens
		run := newTestRun(t, reply, textTurn("ok", model.Usage{}))
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		if got := run.exec.lastRequest(t).Command; !strings.Contains(got, "echo whole") {
			t.Errorf("%q ran: %q", args, got)
		}
		res := toolResults(run.script.requests[1])
		if len(res) != 2 || !strings.Contains(res[1], "the arguments for bash were cut off by the output limit; the call did not run") {
			t.Errorf("%q: %q", args, res)
		}
	}
}

func TestArgumentsMustBeAnObject(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(model.ToolCall{ID: "c1", Name: "bash", Arguments: `["ls"]`}, model.ToolCall{ID: "c2", Name: "bash", Arguments: `{"command":`}),
		textTurn("ok", model.Usage{}))
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	res := toolResults(run.script.requests[1])
	if !strings.Contains(res[0], "not a JSON object") || !strings.Contains(res[1], "not valid JSON") {
		t.Fatalf("%q", res)
	}
}
