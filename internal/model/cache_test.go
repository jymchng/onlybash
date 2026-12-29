package model

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func conversation() []Message {
	return []Message{
		{Role: RoleUser, Content: "list files"},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c0", Name: "bash", Arguments: `{"command":"ls"}`}}},
		{Role: RoleTool, ToolCallID: "c0", Content: "a.txt"},
		{Role: RoleUser, Content: "and now?"},
	}
}

func TestAnthropicStreamAndBreakpoints(t *testing.T) {
	t.Parallel()
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range []string{
			`{"type":"message_start","message":{"id":"m1","model":"claude-x","role":"assistant","usage":{"input_tokens":10,"cache_read_input_tokens":900,"cache_creation_input_tokens":50,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hel"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"lo"}}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"t1","name":"bash","input":{}}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"command\":"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"pwd\"}"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":42}}`,
			`{"type":"message_stop"}`,
		} {
			io.WriteString(w, "event: x\ndata: "+ev+"\n\n")
		}
	}))
	defer srv.Close()
	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "claude-x"})
	resp, err := p.Complete(context.Background(), Request{
		System: "sys", Messages: conversation(), MaxTokens: 128000,
		Tools: []ToolSchema{{Name: "bash"}}, Cache: PromptCache{Key: "ses_1", TTL: "1h"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Message.Content != "Hello" || len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].Arguments != `{"command":"pwd"}` {
		t.Fatalf("message %+v", resp.Message)
	}
	if u := resp.Usage; u.OutputTokens != 42 || u.CacheRead != 900 || u.CacheWrite != 50 || u.InputTokens != 10 {
		t.Fatalf("usage %+v", u)
	}
	if got["stream"] != true || got["max_tokens"] != float64(128000) {
		t.Fatalf("stream/max_tokens: %v %v", got["stream"], got["max_tokens"])
	}
	raw, _ := json.Marshal(got)
	if n := strings.Count(string(raw), `"cache_control"`); n != 4 {
		t.Fatalf("want 4 breakpoints, got %d: %s", n, raw)
	}
	if !strings.Contains(string(raw), `"ttl":"1h"`) {
		t.Fatal("ttl not sent")
	}
	// The newest message carries a breakpoint.
	msgs := got["messages"].([]any)
	last := msgs[len(msgs)-1].(map[string]any)["content"].([]any)
	if last[len(last)-1].(map[string]any)["cache_control"] == nil {
		t.Fatal("last message has no breakpoint")
	}
}

func TestAnthropicCachingOff(t *testing.T) {
	t.Parallel()
	a := &Anthropic{cfg: ProviderConfig{}}
	raw, _ := json.Marshal(a.buildRequest(Request{System: "s", Messages: conversation(), Tools: []ToolSchema{{Name: "x"}}, Cache: PromptCache{Disabled: true}}))
	if strings.Contains(string(raw), "cache_control") {
		t.Fatalf("caching off but breakpoints sent: %s", raw)
	}
}

func TestOpenAICacheStyles(t *testing.T) {
	t.Parallel()
	req := Request{System: "s", Messages: conversation(), Cache: PromptCache{Key: "ses_1"}}

	o := &OpenAI{cfg: ProviderConfig{BaseURL: "https://api.openai.com/v1"}}
	raw, _ := json.Marshal(o.buildRequest(req))
	if !strings.Contains(string(raw), `"prompt_cache_key":"ses_1"`) || strings.Contains(string(raw), "cache_control") {
		t.Fatalf("openai: %s", raw)
	}

	o = &OpenAI{cfg: ProviderConfig{BaseURL: "https://openrouter.ai/api/v1"}}
	raw, _ = json.Marshal(o.buildRequest(req))
	if n := strings.Count(string(raw), "cache_control"); n != 3 || strings.Contains(string(raw), "prompt_cache_key") {
		t.Fatalf("openrouter: %d breakpoints: %s", n, raw)
	}

	o = &OpenAI{cfg: ProviderConfig{BaseURL: "https://api.deepseek.com/v1"}}
	raw, _ = json.Marshal(o.buildRequest(req))
	if strings.Contains(string(raw), "cache_control") || strings.Contains(string(raw), "prompt_cache_key") {
		t.Fatalf("automatic caching needs no hints: %s", raw)
	}

	o = &OpenAI{cfg: ProviderConfig{BaseURL: "https://gw.example/v1", PromptCache: CacheKey}}
	raw, _ = json.Marshal(o.buildRequest(req))
	if !strings.Contains(string(raw), `"prompt_cache_key":"ses_1"`) {
		t.Fatalf("explicit style ignored: %s", raw)
	}
}

func TestOutputCapFromError(t *testing.T) {
	t.Parallel()
	cases := map[string]int{
		"anthropic: status 400: max_tokens: 128000 > 64000, which is the maximum allowed number of output tokens for claude-x": 64000,
		"openai: max_tokens is too large: 128000. This model supports at most 16384 completion tokens":                         16384,
		"groq: `max_completion_tokens` must be less than or equal to `32,768`, the maximum value for this model":               32768,
	}
	for msg, want := range cases {
		if n, ok := OutputCapFromError(errors.New(msg), 128000); !ok || n != want {
			t.Errorf("%q: got %d %v, want %d", msg, n, ok, want)
		}
	}
	if n, ok := OutputCapFromError(errors.New("x refused the request (HTTP 400). x says: max_tokens is too large"), 128000); ok {
		t.Errorf("the status is no limit: %d", n)
	}
	if _, ok := OutputCapFromError(errors.New("rate limited: retry in 30s"), 128000); ok {
		t.Error("unrelated error parsed as a cap")
	}
}

func TestParseCacheStyle(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]CacheStyle{"": CacheAuto, "auto": CacheAuto, "KEY": CacheKey, "cache_control": CacheControl, "none": CacheOff} {
		if got, err := ParseCacheStyle(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if _, err := ParseCacheStyle("bogus"); err == nil {
		t.Error("bogus accepted")
	}
}

func TestEffortInRequests(t *testing.T) {
	t.Parallel()
	a := &Anthropic{cfg: ProviderConfig{}}
	raw, _ := json.Marshal(a.buildRequest(Request{Messages: conversation(), Effort: "xhigh"}))
	if !strings.Contains(string(raw), `"output_config":{"effort":"xhigh"}`) {
		t.Fatalf("anthropic: %s", raw)
	}
	raw, _ = json.Marshal(a.buildRequest(Request{Messages: conversation()}))
	if strings.Contains(string(raw), "output_config") {
		t.Fatalf("anthropic without effort: %s", raw)
	}
	o := &OpenAI{cfg: ProviderConfig{}}
	raw, _ = json.Marshal(o.buildRequest(Request{Messages: conversation(), Effort: "max"}))
	if !strings.Contains(string(raw), `"reasoning_effort":"high"`) {
		t.Fatalf("openai: %s", raw)
	}
	raw, _ = json.Marshal(o.buildRequest(Request{Messages: conversation(), Effort: "low"}))
	if !strings.Contains(string(raw), `"reasoning_effort":"low"`) {
		t.Fatalf("openai low: %s", raw)
	}
}

func TestPromptCacheTTLValues(t *testing.T) {
	t.Parallel()
	for ttl, want := range map[string]string{"": "", "5m": "", "1h": "1h", "24h": "1h", "24H": "1h", " 1h ": "1h"} {
		if got := (PromptCache{TTL: ttl}).ttlValue(); got != want {
			t.Errorf("ttlValue(%q) = %q, want %q", ttl, got, want)
		}
	}
	for ttl, want := range map[string]string{"": "", "5m": "", "1h": "24h", "24h": "24h", "24H": "24h", " 1h ": "24h"} {
		if got := (PromptCache{TTL: ttl}).retentionValue(); got != want {
			t.Errorf("retentionValue(%q) = %q, want %q", ttl, got, want)
		}
	}
}

func TestOpenAIPromptCacheRetention(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		ttl      string
		base     string
		disabled bool
		wantKey  bool
		wantRet  bool
	}{
		{"default", "", "https://api.openai.com/v1", false, true, false},
		{"1h", "1h", "https://api.openai.com/v1", false, true, true},
		{"24h", "24h", "https://api.openai.com/v1", false, true, true},
		{"disabled", "24h", "https://api.openai.com/v1", true, false, false},
		{"gateway keeps breakpoints", "24h", "https://openrouter.ai/api/v1", false, false, false},
	}
	for _, tc := range cases {
		o := &OpenAI{cfg: ProviderConfig{BaseURL: tc.base}}
		raw, _ := json.Marshal(o.buildRequest(Request{
			System:   "sys",
			Messages: conversation(),
			Cache:    PromptCache{Key: "ses_1", TTL: tc.ttl, Disabled: tc.disabled},
		}))
		gotKey := strings.Contains(string(raw), `"prompt_cache_key":"ses_1"`)
		gotRet := strings.Contains(string(raw), `"prompt_cache_retention":"24h"`)
		if gotKey != tc.wantKey || gotRet != tc.wantRet {
			t.Errorf("%s: key=%v retention=%v, want %v/%v: %s", tc.name, gotKey, gotRet, tc.wantKey, tc.wantRet, raw)
		}
		if tc.name == "gateway keeps breakpoints" && strings.Count(string(raw), "cache_control") != 3 {
			t.Errorf("gateway breakpoints: %s", raw)
		}
	}
}

func TestOpenAIUsageCacheAccounting(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name              string
		usage             string
		in, out, read, wr int64
	}{
		{"openai cached", `{"prompt_tokens":1000,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":900}}`, 100, 20, 900, 0},
		{"deepseek hit tokens", `{"prompt_tokens":1000,"completion_tokens":20,"prompt_cache_hit_tokens":800,"prompt_cache_miss_tokens":200}`, 200, 20, 800, 0},
		{"gateway read and write", `{"prompt_tokens":1000,"completion_tokens":20,"cache_read_input_tokens":700,"cache_creation_input_tokens":100}`, 200, 20, 700, 100},
		{"openrouter read and write", `{"prompt_tokens":1000,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":700,"cache_write_tokens":100}}`, 200, 20, 700, 100},
		{"input tokens details", `{"prompt_tokens":500,"completion_tokens":10,"input_tokens_details":{"cached_tokens":400}}`, 100, 10, 400, 0},
		{"cache read detail", `{"prompt_tokens":500,"completion_tokens":10,"cache_read_input_tokens_detail":250}`, 250, 10, 250, 0},
	}
	for _, tc := range cases {
		raw := `{"model":"m","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":` + tc.usage + `}`
		var out openAIResponse
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		u := fromOpenAIResponse(&out).Usage
		if u.InputTokens != tc.in || u.OutputTokens != tc.out || u.CacheRead != tc.read || u.CacheWrite != tc.wr {
			t.Errorf("%s: usage = %+v, want in=%d out=%d read=%d write=%d", tc.name, u, tc.in, tc.out, tc.read, tc.wr)
		}
	}
}

func TestCodexCacheKeyRetentionAndUsage(t *testing.T) {
	t.Parallel()
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hi\"}\n\n"+
			"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":1000,\"output_tokens\":20,\"input_tokens_details\":{\"cached_tokens\":900}}}}\n\n")
	}))
	defer srv.Close()
	p, err := NewFromConfig(ProviderConfig{Name: "chatgpt", Wire: WireCodex, Model: "gpt-5", BaseURL: srv.URL,
		TokenSource: func(context.Context) (string, string, error) { return "tok", "acct", nil }})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Complete(context.Background(), Request{
		System:   "sys",
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Cache:    PromptCache{Key: "ses_1", TTL: "1h"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["prompt_cache_key"] != "ses_1" || got["prompt_cache_retention"] != "24h" {
		t.Fatalf("cache body = %v", got)
	}
	if u := resp.Usage; u.InputTokens != 100 || u.CacheRead != 900 || u.OutputTokens != 20 {
		t.Fatalf("usage = %+v", u)
	}
}

// PRD-044 S44-3: a wire-only reminder is a separate text block after the
// tool result on Anthropic, carrying the newest message's breakpoint, and
// the tool result keeps its exact content.
func TestAnthropicReminderBlock(t *testing.T) {
	t.Parallel()
	a := &Anthropic{cfg: ProviderConfig{}}
	msgs := conversation()[:3]
	msgs[2].Reminder = "<system-reminder>\nRemaining: 5 tokens\n</system-reminder>"
	out := a.buildRequest(Request{System: "sys", Messages: msgs, Cache: PromptCache{}})
	last := out.Messages[len(out.Messages)-1]
	if len(last.Content) != 2 || last.Content[0].Type != "tool_result" || last.Content[0].Content != "a.txt" {
		t.Fatalf("tool message parts: %+v", last.Content)
	}
	if last.Content[1].Type != "text" || last.Content[1].Text != msgs[2].Reminder {
		t.Fatalf("reminder part: %+v", last.Content[1])
	}
	if last.Content[1].CacheControl == nil {
		t.Fatalf("the newest block carries no breakpoint")
	}
	if out.System[0].CacheControl == nil {
		t.Fatalf("system block: %+v", out.System[0])
	}
}

func TestOpenAIAndCodexReminder(t *testing.T) {
	t.Parallel()
	o := &OpenAI{cfg: ProviderConfig{}}
	msgs := conversation()
	msgs[3].Reminder = "<system-reminder>x</system-reminder>"
	out := o.buildRequest(Request{Messages: msgs})
	raw, _ := json.Marshal(out.Messages[len(out.Messages)-1])
	if !strings.Contains(string(raw), `and now?\n\n\u003csystem-reminder\u003ex`) {
		t.Fatalf("openai user message: %s", raw)
	}
	in := codexInput(msgs)
	last := in[len(in)-1]
	if got := last.Content.([]codexContent)[0].Text; got != "and now?\n\n<system-reminder>x</system-reminder>" {
		t.Fatalf("codex: %q", got)
	}
	if withReminder("", "r") != "r" || withReminder("c", "") != "c" {
		t.Fatal("withReminder edge cases")
	}
}
