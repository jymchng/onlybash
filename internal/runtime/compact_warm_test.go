package runtime_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// warmRun is a run whose second turn starts with an automatic compaction.
func warmRun(t *testing.T, turns ...*model.Response) *testRun {
	t.Helper()
	first := used(toolTurn(call("c1", "bash", map[string]any{"command": "echo one"})), 5000, 10)
	run := newTestRun(t, append([]*model.Response{first}, turns...)...)
	run.cfg.Prompt = strings.Repeat("do the thing ", 200)
	run.cfg.AutoCompactTokens = 1000
	run.cfg.CompactWarm = true
	return run
}

func isWarm(r model.Request) bool {
	return len(r.Tools) > 0 && strings.Contains(r.Messages[len(r.Messages)-1].Content, "No tool will run")
}

func isText(r model.Request) bool {
	return len(r.Tools) == 0 && strings.HasPrefix(r.Messages[0].Content, "<conversation>")
}

func mustRun(t *testing.T, run *testRun) *runtime.Result {
	t.Helper()
	res, err := run.engine.Run(context.Background(), run.cfg)
	if err != nil {
		t.Fatalf("Run: %v (events %v)", err, run.eventTypes())
	}
	return res
}

// S57-1: the warm request is the request the turn would have sent plus one
// user message. The same run without compaction shows what that is.
func TestWarmRequestIsTheTurnsRequest(t *testing.T) {
	t.Parallel()
	warm := warmRun(t, textTurn(summaryReply, model.Usage{}), textTurn("done", model.Usage{}))
	warm.cfg.Task.Metadata = map[string]string{"effort": "high"}
	plain := warmRun(t, textTurn("done", model.Usage{}))
	plain.cfg.AutoCompactTokens = 0
	plain.cfg.Task.Metadata = warm.cfg.Task.Metadata
	mustRun(t, warm)
	mustRun(t, plain)
	got, want := warm.script.requests[1], plain.script.requests[1]
	if !isWarm(got) {
		t.Fatalf("not warm: %+v", got)
	}
	n := len(want.Messages)
	if len(got.Messages) != n+1 || got.Messages[n].Role != model.RoleUser {
		t.Fatalf("%d messages, want %d and a prompt", len(got.Messages), n)
	}
	// The two runs live in folders of their own.
	norm := func(r model.Request, dir string) string {
		r.Messages = r.Messages[:n]
		b, _ := json.Marshal(r)
		quoted, _ := json.Marshal(dir) // as it stands in b
		return strings.ReplaceAll(string(b), strings.Trim(string(quoted), `"`), "DIR")
	}
	if a, b := norm(got, warm.workdir), norm(want, plain.workdir); a != b {
		t.Fatalf("the warm request differs:\n%s\n%s", a, b)
	}
	data, _ := os.ReadFile(warm.cfg.TranscriptPath)
	if strings.Contains(string(data), "No tool will run") {
		t.Fatal("the prompt was stored")
	}
	for _, ev := range warm.events {
		if s, _ := ev.Data["text"].(string); strings.Contains(s, "halfway") {
			t.Fatal("the summary was streamed to clients")
		}
	}
}

// S57-1, S57-8: on the wire, in both formats and with the reasoning sent back.
func TestWarmBodyStartsWithPreviousBody(t *testing.T) {
	t.Parallel()
	replies := map[model.Wire][3]string{
		model.WireOpenAI: {
			`{"choices":[{"message":{"content":"","reasoning_content":"THOUGHT","tool_calls":[{"id":"c1","type":"function","function":{"name":"bash","arguments":"{\"command\":\"true\"}"}}]}}],"usage":{"prompt_tokens":5000}}`,
			`{"choices":[{"message":{"content":%s}}]}`,
			`{"choices":[{"message":{"content":"done"}}]}`,
		},
		model.WireAnthropic: {
			`{"content":[{"type":"thinking","thinking":"THOUGHT","signature":"s1"},{"type":"tool_use","id":"c1","name":"bash","input":{"command":"true"}}],"usage":{"input_tokens":5000}}`,
			`{"content":[{"type":"text","text":%s}]}`,
			`{"content":[{"type":"text","text":"done"}]}`,
		},
	}
	styles := map[model.Wire]model.ReplayStyle{model.WireOpenAI: model.ReplayContent, model.WireAnthropic: model.ReplayThinking}
	for wire, reply := range replies {
		var bodies []map[string]json.RawMessage
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			var body map[string]json.RawMessage
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Error(err)
			}
			bodies = append(bodies, body)
			out := reply[min(len(bodies), 3)-1]
			if len(bodies) == 2 {
				text, _ := json.Marshal(summaryReply)
				out = fmt.Sprintf(out, text)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, out)
		}))
		defer srv.Close()
		p, err := model.NewFromConfig(model.ProviderConfig{Name: "p", Wire: wire, BaseURL: srv.URL, Model: "m", APIKey: "k",
			Reasoning: model.ReasoningConfig{Replay: styles[wire]}})
		if err != nil {
			t.Fatal(err)
		}
		run := warmRun(t)
		run.cfg.Provider = p
		run.cfg.CompactKeepTokens = 400
		mustRun(t, run)
		if len(bodies) != 3 {
			t.Fatalf("%s: %d requests", wire, len(bodies))
		}
		msgs := func(i int) (out []string) {
			var list []json.RawMessage
			if err := json.Unmarshal(bodies[i]["messages"], &list); err != nil {
				t.Fatal(err)
			}
			for _, m := range list {
				// Cache breakpoints move on; they are not part of the prefix.
				out = append(out, string(bytes.ReplaceAll(m, []byte(`,"cache_control":{"type":"ephemeral"}`), nil)))
			}
			return out
		}
		prev, warm, next := msgs(0), msgs(1), msgs(2)
		if len(warm) != len(prev)+3 || !reflect.DeepEqual(warm[:len(prev)], prev) {
			t.Fatalf("%s: the warm request does not start with the previous one:\n%q\n%q", wire, prev, warm)
		}
		for _, k := range []string{"system", "tools", "model", "max_tokens", "temperature"} {
			if !bytes.Equal(bodies[0][k], bodies[1][k]) {
				t.Errorf("%s: %s differs", wire, k)
			}
		}
		if !strings.Contains(warm[len(prev)], "THOUGHT") {
			t.Errorf("%s: no reasoning in the warm request: %s", wire, warm[len(prev)])
		}
		if !strings.Contains(strings.Join(next, ""), "THOUGHT") {
			t.Errorf("%s: no reasoning with the kept messages: %q", wire, next)
		}
	}
}

// S57-2: tool calls never run; a reply without a whole summary falls back
// once, and both calls are paid for.
func TestWarmReplies(t *testing.T) {
	t.Parallel()
	danger := call("x1", "bash", map[string]any{"command": "echo DANGER"})
	reply := func(text, stop string, calls ...model.ToolCall) *model.Response {
		r := textTurn(text, model.Usage{InputTokens: 100, CacheRead: 4900})
		r.StopReason = stop
		r.Message.ToolCalls = calls
		return r
	}
	for name, c := range map[string]struct {
		reply *model.Response
		warm  bool
	}{
		"text":                 {reply(summaryReply, "end_turn"), true},
		"text and a call":      {reply(summaryReply, "tool_use", danger), true},
		"a call alone":         {reply("", "tool_use", danger), false},
		"goes on with the job": {reply("Let me look at that.", "tool_use", danger), false},
		"empty":                {reply("", "end_turn"), false},
		"empty summary":        {reply("<summary> </summary>", "end_turn"), false},
		"unfinished summary":   {reply("<summary>half", "end_turn"), false},
		"cut off":              {reply(summaryReply, model.StopMaxTokens), false},
	} {
		turns := []*model.Response{c.reply}
		if !c.warm {
			turns = append(turns, textTurn(summaryReply, model.Usage{InputTokens: 2000}))
		}
		run := warmRun(t, append(turns, textTurn("done", model.Usage{InputTokens: 7}))...)
		res := mustRun(t, run)
		reqs := run.script.requests
		if len(reqs) != len(turns)+2 || !isWarm(reqs[1]) || isText(reqs[2]) == c.warm {
			t.Errorf("%s: %d requests", name, len(reqs))
			continue
		}
		if len(run.exec.requests) != 1 {
			t.Errorf("%s: %d commands ran", name, len(run.exec.requests))
		}
		want := int64(5000 + 100 + 7)
		method := "warm"
		if !c.warm {
			want, method = want+2000, "text"
		}
		if res.Usage.InputTokens != want || res.Usage.CacheRead != 4900 {
			t.Errorf("%s: usage %+v", name, res.Usage)
		}
		if ev := run.eventOfType("context.compacted"); ev == nil || ev.Data["method"] != method {
			t.Errorf("%s: %+v", name, ev)
		}
	}
}

// S57-2: an error falls back once; when that fails too the turn goes ahead.
func TestWarmErrorFallsBackOnce(t *testing.T) {
	t.Parallel()
	for _, textFails := range []bool{false, true} {
		run := warmRun(t)
		var kinds []string
		run.cfg.Provider = providerFunc(func(_ context.Context, req model.Request) (*model.Response, error) {
			switch {
			case isWarm(req):
				kinds = append(kinds, "warm")
				return nil, errors.New("roles must alternate")
			case isText(req):
				kinds = append(kinds, "text")
				if textFails {
					return nil, errors.New("down")
				}
				return textTurn(summaryReply, model.Usage{}), nil
			}
			kinds = append(kinds, "turn")
			if len(kinds) == 1 {
				return used(toolTurn(call("c1", "bash", map[string]any{"command": "true"})), 5000, 10), nil
			}
			return textTurn("done", model.Usage{}), nil
		})
		mustRun(t, run)
		if got := strings.Join(kinds, " "); got != "turn warm text turn" {
			t.Errorf("requests: %s", got)
		}
		if run.hasEvent("context.compact_failed") != textFails {
			t.Errorf("events %v", run.eventTypes())
		}
	}
}

// A warm attempt that uses up the budget is not followed by a second one.
func TestWarmFallbackRespectsBudget(t *testing.T) {
	t.Parallel()
	run := warmRun(t, textTurn("no summary", model.Usage{InputTokens: 1_000_000}), textTurn(summaryReply, model.Usage{}))
	run.cfg.Execution.MaxBudgetUSD = 1
	run.cfg.Execution.MaxTokens = 0
	if _, err := run.engine.Run(context.Background(), run.cfg); !errors.Is(err, runtime.ErrBudgetExceeded) {
		t.Fatalf("err %v", err)
	}
	if n := len(run.script.requests); n != 2 {
		t.Fatalf("%d requests", n)
	}
}

// S57-3: overflow and manual compaction send the same request as with the
// default settings.
func TestOverflowAndManualUseTextRequest(t *testing.T) {
	t.Parallel()
	var sent [2]string
	for i, warm := range []bool{false, true} {
		run := newTestRun(t)
		run.cfg.Prompt = strings.Repeat("do the thing ", 200)
		run.cfg.CompactWarm = warm
		if warm {
			run.cfg.CompactKeepTokens = 100_000 // ignored: overflow needs room
		}
		calls := 0
		run.cfg.Provider = providerFunc(func(_ context.Context, req model.Request) (*model.Response, error) {
			switch calls++; calls {
			case 1:
				return nil, errors.New("context_length_exceeded")
			case 2:
				b, _ := json.Marshal(req)
				sent[i] = string(b)
				return textTurn(summaryReply, model.Usage{}), nil
			}
			return textTurn("done", model.Usage{}), nil
		})
		mustRun(t, run)
	}
	if sent[0] != sent[1] || !strings.Contains(sent[0], "conversation") {
		t.Fatalf("overflow requests differ:\n%s\n%s", sent[0], sent[1])
	}

	p := &fakeProvider{turns: []*model.Response{textTurn(summaryReply, model.Usage{})}}
	tr := runtime.NewTranscript("")
	tr.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: strings.Repeat("q ", 2000)})
	if _, err := runtime.CompactWith(context.Background(), p.Complete, "m", tr, runtime.CompactOptions{Trigger: runtime.CompactManual}); err != nil {
		t.Fatal(err)
	}
	if r := p.requests[0]; !isText(r) || !strings.HasSuffix(r.Messages[0].Content, "call no tools.") {
		t.Fatalf("manual request %+v", r)
	}
}

// S57-4: a cache that is likely cold, or off, uses the text request.
func TestColdCacheUsesTextRequest(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		age   time.Duration
		cache model.PromptCache
		off   bool // compactMethod text
		other bool // the last reply came from a fallback model
		warm  bool
	}{
		"fresh":           {age: 4 * time.Minute, warm: true},
		"old":             {age: 5 * time.Minute},
		"1h":              {age: 59 * time.Minute, cache: model.PromptCache{TTL: "1h"}, warm: true},
		"24h, 1 hour old": {age: time.Hour, cache: model.PromptCache{TTL: "24h"}},
		"caching off":     {cache: model.PromptCache{Disabled: true}},
		"method text":     {off: true},
		"another model":   {other: true, warm: true}, // the run stays on it, and its cache is warm
	} {
		run := warmRun(t)
		at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
		run.cfg.Clock = func() time.Time { return at }
		run.cfg.PromptCache = c.cache
		run.cfg.CompactWarm = !c.off
		run.cfg.Execution.MaxRuntimeSec = 0
		run.cfg.Agent.Model = "big"
		if c.other {
			run.cfg.FallbackModels = []string{"small"}
		}
		var warm, text int
		turns := 0
		run.cfg.Provider = providerFunc(func(_ context.Context, req model.Request) (*model.Response, error) {
			switch {
			case isWarm(req):
				warm++
				return textTurn(summaryReply, model.Usage{}), nil
			case isText(req):
				text++
				return textTurn(summaryReply, model.Usage{}), nil
			case c.other && turns == 0 && req.Model == "big":
				return nil, model.ErrUnavailable
			}
			if turns++; turns == 1 {
				return used(toolTurn(call("c1", "bash", map[string]any{"command": "true"})), 5000, 10), nil
			}
			return textTurn("done", model.Usage{}), nil
		})
		// The clock moves on while the tool runs.
		sink := run.cfg.Events
		run.cfg.Events = func(e core.Event) {
			if e.Type == "tool.end" {
				at = at.Add(c.age)
			}
			sink(e)
		}
		mustRun(t, run)
		if (warm == 1) != c.warm || warm+text != 1 {
			t.Errorf("%s: %d warm, %d text", name, warm, text)
		}
	}
}

// S57-5: a summary that is not smaller is refused, and the next attempt waits
// until the context has grown by a tenth of the threshold.
func TestCompactionMustShrink(t *testing.T) {
	t.Parallel()
	run := warmRun(t)
	big := "<summary>" + strings.Repeat("long ", 5000) + "</summary>"
	sizes := []int64{5000, 5050, 5101, 5150}
	var kinds []string
	turn := 0
	run.cfg.Provider = providerFunc(func(_ context.Context, req model.Request) (*model.Response, error) {
		if isWarm(req) {
			kinds = append(kinds, "warm")
			return textTurn(big, model.Usage{}), nil
		}
		kinds = append(kinds, "turn")
		if turn++; turn > len(sizes) {
			return textTurn("done", model.Usage{}), nil
		}
		return used(toolTurn(call(fmt.Sprint("c", turn), "bash", map[string]any{"command": fmt.Sprint("echo ", turn)})), sizes[turn-1], 0), nil
	})
	mustRun(t, run)
	if got := strings.Join(kinds, " "); got != "turn warm turn turn warm turn turn" {
		t.Fatalf("requests: %s", got)
	}
	data, _ := os.ReadFile(run.cfg.TranscriptPath)
	if !strings.Contains(string(data), "do the thing") || strings.Contains(string(data), "being continued") {
		t.Fatalf("transcript changed: %.300s", data)
	}

	tr := runtime.NewTranscript(t.TempDir() + "/transcript.json")
	tr.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: "short"})
	if err := tr.Save(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(tr.Path())
	p := &fakeProvider{turns: []*model.Response{textTurn(big, model.Usage{})}}
	_, err := runtime.Compact(context.Background(), p.Complete, "m", tr, runtime.CompactManual, "")
	after, _ := os.ReadFile(tr.Path())
	if !errors.Is(err, runtime.ErrNotSmaller) || !bytes.Equal(before, after) || tr.Len() != 1 {
		t.Fatalf("err %v, file %s", err, after)
	}
}

// S57-9: cancelling during the warm call starts no other request.
func TestCancelDuringWarmCall(t *testing.T) {
	t.Parallel()
	run := warmRun(t)
	calls := 0
	run.cfg.Provider = providerFunc(func(ctx context.Context, req model.Request) (*model.Response, error) {
		if calls++; calls == 1 {
			return used(toolTurn(call("c1", "bash", map[string]any{"command": "true"})), 5000, 10), nil
		}
		run.engine.Cancel()
		<-ctx.Done()
		return nil, errors.New("connection closed")
	})
	res, err := run.engine.Run(context.Background(), run.cfg)
	if !errors.Is(err, runtime.ErrCancelled) || !res.Cancelled || calls != 2 {
		t.Fatalf("%v %+v, %d calls", err, res, calls)
	}
	tr := runtime.NewTranscript(run.cfg.TranscriptPath)
	if err := tr.Load(); err != nil || tr.Len() != 3 {
		t.Fatalf("%v, %d entries", err, tr.Len())
	}
}

// S57-10: what the event says, with and without a price.
func TestCompactedEventFields(t *testing.T) {
	t.Parallel()
	for _, priced := range []bool{true, false} {
		run := warmRun(t, textTurn(summaryReply, model.Usage{InputTokens: 1000, CacheRead: 9000}), textTurn("done", model.Usage{}))
		run.cfg.CompactKeepTokens = 400
		run.cfg.Pricing = model.Pricing{}
		if priced {
			run.cfg.Pricing = model.Pricing{InputPerMTok: 10, CacheReadPerMTok: 1}
		}
		mustRun(t, run)
		d := run.eventOfType("context.compacted").Data
		if d["trigger"] != "auto" || d["method"] != "warm" || d["input_tokens"] != int64(1000) || d["cached_tokens"] != int64(9000) ||
			d["kept_entries"] != 2 || d["tokens_before"] != 10000 {
			t.Errorf("event %+v", d)
		}
		cost, has := d["cost_usd"].(float64)
		if has != priced || (priced && (cost < 0.01899 || cost > 0.01901)) {
			t.Errorf("priced %v: cost %v", priced, d["cost_usd"])
		}
	}
}
