package model

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/steadytest"
)

func TestNewFromConfig(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		cfg     ProviderConfig
		want    string
		wantErr bool
	}{
		{"anthropic", ProviderConfig{Name: "anthropic", APIKey: "k"}, "anthropic", false},
		{"claude alias", ProviderConfig{Name: "Claude", APIKey: "k"}, "anthropic", false},
		{"openai", ProviderConfig{Name: "openai", APIKey: "k"}, "openai", false},
		{"compatible", ProviderConfig{Name: "openai-compatible"}, "openai", false},
		{"fake", ProviderConfig{Name: "fake"}, "fake", false},
		{"unknown", ProviderConfig{Name: "bedrock"}, "", true},
		{"empty", ProviderConfig{}, "", true},
		{"anthropic without key", ProviderConfig{Name: "anthropic"}, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, err := NewFromConfig(tc.cfg)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got provider %v", p)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if p.Name() != tc.want {
				t.Fatalf("name = %q, want %q", p.Name(), tc.want)
			}
		})
	}
}

func TestAnthropicComplete(t *testing.T) {
	t.Parallel()
	var gotBody anthropicRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "test-key" {
			t.Errorf("x-api-key = %q", got)
		}
		if got := r.Header.Get("anthropic-version"); got == "" {
			t.Error("missing anthropic-version")
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &gotBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{
			"id":"msg_1","model":"claude-sonnet-5-5","role":"assistant","stop_reason":"tool_use",
			"content":[
				{"type":"text","text":"Looking."},
				{"type":"tool_use","id":"call_1","name":"bash","input":{"command":"ls"}}
			],
			"usage":{"input_tokens":12,"output_tokens":7,"cache_read_input_tokens":3}
		}`)
	}))
	defer srv.Close()

	p, err := NewAnthropic(ProviderConfig{APIKey: "test-key", BaseURL: srv.URL, Model: "claude-sonnet-5-5"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Complete(context.Background(), Request{
		System: "be helpful",
		Messages: []Message{
			{Role: RoleUser, Content: "list files"},
			{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "call_0", Name: "bash", Arguments: `{"command":"pwd"}`}}},
			{Role: RoleTool, ToolCallID: "call_0", Content: "/workspace"},
		},
		Tools: []ToolSchema{{Name: "bash", Description: "run", Parameters: map[string]any{"type": "object"}}},
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if resp.Message.Content != "Looking." {
		t.Fatalf("content = %q", resp.Message.Content)
	}
	if len(resp.Message.ToolCalls) != 1 {
		t.Fatalf("tool calls = %d, want 1", len(resp.Message.ToolCalls))
	}
	tc := resp.Message.ToolCalls[0]
	if tc.ID != "call_1" || tc.Name != "bash" {
		t.Fatalf("tool call = %+v", tc)
	}
	var args map[string]string
	if err := json.Unmarshal([]byte(tc.Arguments), &args); err != nil || args["command"] != "ls" {
		t.Fatalf("arguments = %q, err=%v", tc.Arguments, err)
	}
	if resp.StopReason != "tool_use" {
		t.Fatalf("stop reason = %q", resp.StopReason)
	}
	if resp.Usage.InputTokens != 12 || resp.Usage.OutputTokens != 7 || resp.Usage.CacheRead != 3 {
		t.Fatalf("usage = %+v", resp.Usage)
	}

	// Mapping checks on the outbound request.
	if len(gotBody.System) != 1 || gotBody.System[0].Text != "be helpful" {
		t.Fatalf("system = %+v", gotBody.System)
	}
	// The tool block carries the second cache breakpoint.
	if len(gotBody.Tools) != 1 || gotBody.Tools[0].CacheControl == nil {
		t.Fatalf("last tool missing cache_control: %+v", gotBody.Tools)
	}
	if len(gotBody.Tools) != 1 || gotBody.Tools[0].Name != "bash" {
		t.Fatalf("tools = %+v", gotBody.Tools)
	}
	if len(gotBody.Messages) != 3 {
		t.Fatalf("messages = %d, want 3", len(gotBody.Messages))
	}
	if gotBody.Messages[1].Content[0].Type != "tool_use" {
		t.Fatalf("assistant block = %+v", gotBody.Messages[1].Content)
	}
	if gotBody.Messages[2].Content[0].Type != "tool_result" ||
		gotBody.Messages[2].Content[0].ToolUseID != "call_0" {
		t.Fatalf("tool result block = %+v", gotBody.Messages[2].Content)
	}
}

func TestAnthropicSystemMessageFolds(t *testing.T) {
	t.Parallel()
	var gotBody anthropicRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		io.WriteString(w, `{"content":[{"type":"text","text":"ok"}],"usage":{}}`)
	}))
	defer srv.Close()

	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "test-model"})
	_, err := p.Complete(context.Background(), Request{
		Messages: []Message{{Role: RoleSystem, Content: "sys"}, {Role: RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotBody.System) != 1 || gotBody.System[0].Text != "sys" {
		t.Fatalf("system = %+v, want one block \"sys\"", gotBody.System)
	}
	// The system block must carry a cache breakpoint.
	if gotBody.System[0].CacheControl == nil || gotBody.System[0].CacheControl.Type != "ephemeral" {
		t.Fatalf("system block missing cache_control: %+v", gotBody.System[0])
	}
	if len(gotBody.Messages) != 1 || gotBody.Messages[0].Role != RoleUser {
		t.Fatalf("messages = %+v", gotBody.Messages)
	}
}

func TestOpenAIComplete(t *testing.T) {
	t.Parallel()
	var gotBody openAIRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			t.Errorf("authorization = %q", got)
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		io.WriteString(w, `{
			"model":"gpt-5","choices":[
				{"message":{"role":"assistant","content":"",
				 "tool_calls":[{"id":"call_1","type":"function",
				   "function":{"name":"bash","arguments":"{\"command\":\"ls\"}"}}]},
				 "finish_reason":"tool_calls"}
			],
			"usage":{"prompt_tokens":20,"completion_tokens":5}
		}`)
	}))
	defer srv.Close()

	p, err := NewOpenAI(ProviderConfig{APIKey: "sk-test", BaseURL: srv.URL, Model: "gpt-5"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Complete(context.Background(), Request{
		System: "sys",
		Messages: []Message{
			{Role: RoleUser, Content: "list"},
			{Role: RoleTool, ToolCallID: "call_0", Content: "out"},
		},
		Tools: []ToolSchema{{Name: "bash", Parameters: map[string]any{"type": "object"}}},
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].Name != "bash" {
		t.Fatalf("tool calls = %+v", resp.Message.ToolCalls)
	}
	if resp.StopReason != "tool_use" {
		t.Fatalf("stop = %q", resp.StopReason)
	}
	if resp.Usage.InputTokens != 20 || resp.Usage.OutputTokens != 5 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
	if gotBody.Messages[0].Role != RoleSystem || gotBody.Messages[0].Content != "sys" {
		t.Fatalf("system message = %+v", gotBody.Messages[0])
	}
	if gotBody.Messages[2].ToolCallID != "call_0" {
		t.Fatalf("tool message = %+v", gotBody.Messages[2])
	}
	if len(gotBody.Tools) != 1 || gotBody.Tools[0].Function.Name != "bash" {
		t.Fatalf("tools = %+v", gotBody.Tools)
	}
}

func TestOpenAIBaseURLWithVersion(t *testing.T) {
	t.Parallel()
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{}}`)
	}))
	defer srv.Close()

	p, _ := NewOpenAI(ProviderConfig{BaseURL: srv.URL + "/v1", Model: "test-model"})
	resp, err := p.Complete(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != "end_turn" { // in Anthropic's words, as for every provider
		t.Errorf("stop reason %q", resp.StopReason)
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("path = %q", gotPath)
	}
}

func TestRetryOnTransientErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		statuses   []int
		wantErr    error
		wantAnyErr bool
		wantCalls  int32
		newProider func(base string) (Provider, error)
	}{
		{
			name:      "anthropic 500 then ok",
			statuses:  []int{500, 200},
			wantCalls: 2,
			newProider: func(base string) (Provider, error) {
				return NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: base, Model: "test-model"})
			},
		},
		{
			name:      "openai 503 then ok",
			statuses:  []int{503, 200},
			wantCalls: 2,
			newProider: func(base string) (Provider, error) {
				return NewOpenAI(ProviderConfig{BaseURL: base, Model: "test-model"})
			},
		},
		{
			name:      "anthropic 429 exhausted",
			statuses:  []int{429, 429, 429},
			wantErr:   ErrRateLimited,
			wantCalls: 10, // PRD-045: ten attempts by default
			newProider: func(base string) (Provider, error) {
				return NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: base, Model: "test-model"})
			},
		},
		{
			name:       "openai 500 exhausted",
			statuses:   []int{500, 500, 500},
			wantAnyErr: true,
			wantCalls:  10,
			newProider: func(base string) (Provider, error) {
				return NewOpenAI(ProviderConfig{BaseURL: base, Model: "test-model"})
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var calls int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := atomic.AddInt32(&calls, 1)
				idx := int(n - 1)
				if idx >= len(tc.statuses) {
					idx = len(tc.statuses) - 1
				}
				status := tc.statuses[idx]
				w.WriteHeader(status)
				if status == 200 {
					io.WriteString(w, `{"content":[{"type":"text","text":"ok"}],"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{}}`)
					return
				}
				io.WriteString(w, `{"error":{"message":"boom"}}`)
			}))
			defer srv.Close()

			p, err := tc.newProider(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.Complete(context.Background(), Request{})
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
			} else if tc.wantAnyErr {
				if err == nil {
					t.Fatal("expected an error")
				}
			} else if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got := atomic.LoadInt32(&calls); got != tc.wantCalls {
				t.Fatalf("calls = %d, want %d", got, tc.wantCalls)
			}
		})
	}
}

func TestErrorMapping(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"429", 429, `{"error":{"message":"slow down"}}`, ErrRateLimited},
		{"anthropic context", 400, `{"error":{"message":"prompt is too long: 300000 tokens > 200000 maximum"}}`, ErrContextOverflow},
		{"openai context", 400, `{"error":{"message":"This model's maximum context length is 128000 tokens"}}`, ErrContextOverflow},
		{"400 other", 400, `{"error":{"message":"bad tool schema"}}`, ErrInvalidRequest},
		{"401", 401, `{"error":{"message":"unauthorized"}}`, ErrInvalidRequest},
		{"413", 413, `{"error":{"type":"request_too_large","message":"Request exceeds the maximum size"}}`, ErrContextOverflow},
		{"no such model", 404, `{"error":{"code":"model_not_found","message":"The model x does not exist"}}`, ErrUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()

			providers := []Provider{}
			a, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "test-model"})
			providers = append(providers, a)
			o, _ := NewOpenAI(ProviderConfig{BaseURL: srv.URL, Model: "test-model"})
			providers = append(providers, o)

			for _, p := range providers {
				_, err := p.Complete(context.Background(), Request{})
				if !errors.Is(err, tc.want) {
					t.Fatalf("%s: err = %v, want %v", p.Name(), err, tc.want)
				}
			}
		})
	}
}

func TestContextCancellation(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "test-model"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Complete(ctx, Request{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}

	o, _ := NewOpenAI(ProviderConfig{BaseURL: srv.URL, Model: "test-model"})
	if _, err := o.Complete(ctx, Request{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("openai err = %v, want context.Canceled", err)
	}
}

func TestFakeScripting(t *testing.T) {
	t.Parallel()
	boom := errors.New("model exploded")
	f := NewFake([]FakeTurn{
		{Text: "thinking", ToolCalls: []ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"ls"}`}},
			Usage: Usage{InputTokens: 3, OutputTokens: 4}},
		{Err: boom},
		{Text: "done", Usage: Usage{InputTokens: 5, OutputTokens: 6}},
	})
	ctx := context.Background()

	r1, err := f.Complete(ctx, Request{Model: "fake-1", System: "s",
		Messages: []Message{{Role: RoleUser, Content: "go"}}})
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	if r1.Message.Content != "thinking" || len(r1.Message.ToolCalls) != 1 || r1.StopReason != "tool_use" {
		t.Fatalf("turn 1 = %+v", r1)
	}
	if r1.Usage.Total() != 7 {
		t.Fatalf("usage = %+v", r1.Usage)
	}

	if _, err := f.Complete(ctx, Request{}); !errors.Is(err, boom) {
		t.Fatalf("turn 2 err = %v, want scripted error", err)
	}

	r3, err := f.Complete(ctx, Request{})
	if err != nil || r3.Message.Content != "done" {
		t.Fatalf("turn 3 = %+v, %v", r3, err)
	}

	// Exhausted script yields a terminal empty response, not an error.
	r4, err := f.Complete(ctx, Request{Model: "m"})
	if err != nil || r4.Message.Content != "" || len(r4.Message.ToolCalls) != 0 {
		t.Fatalf("turn 4 = %+v, %v", r4, err)
	}
	if r4.StopReason != "end_turn" {
		t.Fatalf("stop = %q", r4.StopReason)
	}

	if f.Calls() != 4 {
		t.Fatalf("calls = %d, want 4", f.Calls())
	}
	reqs := f.Requests()
	if len(reqs) != 4 {
		t.Fatalf("recorded requests = %d, want 4", len(reqs))
	}
	if reqs[0].Model != "fake-1" || reqs[0].Messages[0].Content != "go" {
		t.Fatalf("recorded request = %+v", reqs[0])
	}

	// Recorded requests must be isolated from caller mutation.
	reqs[0].Messages[0].Content = "mutated"
	if f.Requests()[0].Messages[0].Content != "go" {
		t.Fatal("recorded request was mutated through a read copy")
	}
}

func TestFakeConcurrent(t *testing.T) {
	t.Parallel()
	script := make([]FakeTurn, 50)
	for i := range script {
		script[i] = FakeTurn{Text: "ok"}
	}
	f := NewFake(script)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.Complete(context.Background(), Request{}); err != nil {
				t.Errorf("complete: %v", err)
			}
		}()
	}
	wg.Wait()
	if f.Calls() != 50 {
		t.Fatalf("calls = %d, want 50", f.Calls())
	}
}

func TestFakeContextCancelled(t *testing.T) {
	t.Parallel()
	f := NewFake([]FakeTurn{{Text: "x"}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.Complete(ctx, Request{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if f.Calls() != 0 {
		t.Fatalf("calls = %d, want 0", f.Calls())
	}
}

func TestIsContextOverflow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want bool
	}{
		{"prompt is too long: 300000 tokens", true},
		{"maximum context length is 128000 tokens", true},
		{"too many tokens in request", true},
		{"bad tool schema", false},
		{"context: missing field", false},
		// Google, xAI, llama.cpp, Groq, Ollama.
		{"The input token count (1200000) exceeds the maximum number of tokens allowed (1048576).", true},
		{"This model's maximum prompt length is 131072 but the request contains 150000 tokens.", true},
		{"the request exceeds the available context size, try increasing it", true},
		{"Please reduce the length of the messages or completion.", true},
		{"prompt too long; exceeded max context length by 5 tokens", true},
		// Summarising the conversation would not help.
		{"Too many tokens, please wait before trying again.", false},
		{"Too many tokens per day, please wait before trying again.", false},
		{"max_tokens: 100000 > 64000, which is the maximum allowed number of output tokens", false},
		{"Invalid 'prompt_cache_key': string too long. Expected a string with maximum length 64.", false},
	}
	for _, tc := range tests {
		if got := isContextOverflow(tc.in); got != tc.want {
			t.Fatalf("isContextOverflow(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestEndpointURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		base, version, path, want string
	}{
		{"https://api.openai.com", "v1", "chat/completions", "https://api.openai.com/v1/chat/completions"},
		{"https://x/v1", "v1", "chat/completions", "https://x/v1/chat/completions"},
	}
	for _, tc := range tests {
		if got := endpointURL(tc.base, tc.version, tc.path); got != tc.want {
			t.Fatalf("endpointURL = %q, want %q", got, tc.want)
		}
	}
}

// TestDefaultClientHasTimeout guards against an unbounded provider call that
// would silently consume the whole run budget.
func TestDefaultClientHasTimeout(t *testing.T) {
	if defaultHTTPClient().Timeout <= 0 {
		t.Fatal("default HTTP client must have a timeout")
	}
}

func TestUsageCostChargesCacheReadsAtCacheRate(t *testing.T) {
	t.Parallel()
	p := Pricing{InputPerMTok: 3, OutputPerMTok: 15, CacheReadPerMTok: 0.3}
	// 1M uncached input + 1M cached + 1M output.
	cost := UsageCost(Usage{InputTokens: 1_000_000, CacheRead: 1_000_000, OutputTokens: 1_000_000}, p)
	want := 3.0 + 0.3 + 15.0
	if diff := cost - want; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("cost = %v, want %v", cost, want)
	}
}

func TestCacheReadRateFallsBackToInput(t *testing.T) {
	t.Parallel()
	p := Pricing{InputPerMTok: 3}
	if got := p.CacheReadRate(); got != 3 {
		t.Fatalf("got %v", got)
	}
}

func TestNormalizeUsageSubtractsCachedFromPrompt(t *testing.T) {
	t.Parallel()
	u := NormalizeUsage(Usage{InputTokens: 1000, CacheRead: 800, OutputTokens: 10}, true)
	if u.InputTokens != 200 {
		t.Fatalf("input = %d, want 200", u.InputTokens)
	}
	if u.CacheRead != 800 {
		t.Fatalf("cache = %d", u.CacheRead)
	}
	// Anthropic-style usage must be left alone.
	u2 := NormalizeUsage(Usage{InputTokens: 200, CacheRead: 800}, false)
	if u2.InputTokens != 200 {
		t.Fatalf("input = %d", u2.InputTokens)
	}
}

func TestNormalizeUsageIgnoresImpossibleCacheCount(t *testing.T) {
	t.Parallel()
	// A provider claiming more cached than prompt tokens is not adjusted.
	u := NormalizeUsage(Usage{InputTokens: 10, CacheRead: 500}, true)
	if u.InputTokens != 10 {
		t.Fatalf("input = %d", u.InputTokens)
	}
}

// A keyless gateway or local server ("auth": "none") runs without a key and
// gets no auth header; without KeyOptional the key is still required.
func TestAnthropicKeyOptional(t *testing.T) {
	t.Parallel()
	if _, err := NewAnthropic(ProviderConfig{BaseURL: "http://localhost:1"}); err == nil {
		t.Fatal("a key should be required by default")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("no auth header expected, got x-api-key=%q authorization=%q", r.Header.Get("x-api-key"), r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"m","model":"gpt-6-luna","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Hi"}],"usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	defer srv.Close()
	p, err := NewAnthropic(ProviderConfig{BaseURL: srv.URL, Model: "gpt-6-luna", KeyOptional: true})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if err != nil || resp.Message.Content != "Hi" {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

// TestMain shortens the retry backoff (PRD-045) so tests that exhaust the
// default ten attempts take milliseconds.
func TestMain(m *testing.M) {
	retryBase = time.Millisecond
	os.Exit(m.Run())
}

// retryServer refuses with the given statuses and headers, then answers.
func retryServer(t *testing.T, refusals int, status int, header map[string]string, body string) (*httptest.Server, *int32) {
	t.Helper()
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if int(atomic.AddInt32(&calls, 1)) <= refusals {
			for k, v := range header {
				w.Header().Set(k, v)
			}
			w.WriteHeader(status)
			io.WriteString(w, body)
			return
		}
		io.WriteString(w, `{"content":[{"type":"text","text":"ok"}],"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{}}`)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

// S45-1/S45-2: a 429 with Retry-After and a 529 overloaded are waited out,
// each wait is reported with the provider's reason and guidance.
func TestRetryHonoursRetryAfterAndReports(t *testing.T) {
	t.Parallel()
	srv, calls := retryServer(t, 2, 429, map[string]string{"Retry-After": "0.05"}, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`)
	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "m"})
	var got []RetryInfo
	var mu sync.Mutex
	ctx := WithRetryNotifier(context.Background(), func(i RetryInfo) { mu.Lock(); got = append(got, i); mu.Unlock() })
	start := time.Now()
	if _, err := p.Complete(ctx, Request{}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	took := time.Since(start)
	if atomic.LoadInt32(calls) != 3 || len(got) != 2 {
		t.Fatalf("calls %d, notices %d", atomic.LoadInt32(calls), len(got))
	}
	// The waits are the test; the clock of a virtual machine can run a
	// little behind its timers.
	if got[0].Delay < 50*time.Millisecond || got[1].Delay < 50*time.Millisecond || took < 80*time.Millisecond {
		t.Fatalf("Retry-After not honoured: %s, %+v", took, got)
	}
	if got[0].Status != 429 || got[0].RetryAfter != 50*time.Millisecond || got[0].Reason != "rate_limit_error: slow down" || got[0].MaxAttempts != 10 || got[1].Attempt != 2 {
		t.Fatalf("notice %+v", got[0])
	}

	srv2, _ := retryServer(t, 3, 529, nil, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
	p2, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv2.URL, Model: "m"})
	var reasons []string
	ctx2 := WithRetryNotifier(context.Background(), func(i RetryInfo) { reasons = append(reasons, i.Reason) })
	if _, err := p2.Complete(ctx2, Request{}); err != nil {
		t.Fatalf("529: %v", err)
	}
	if len(reasons) != 3 || reasons[0] != "overloaded_error: Overloaded" {
		t.Fatalf("reasons %v", reasons)
	}

	srv3, _ := retryServer(t, 1, 503, nil, `{"error":{"message":"busy","code":"unavailable"}}`)
	p3, _ := NewOpenAI(ProviderConfig{BaseURL: srv3.URL, Model: "m"})
	if _, err := p3.Complete(context.Background(), Request{}); err != nil {
		t.Fatalf("503: %v", err)
	}
}

// S45-3: guidance beyond the retry budget fails at once and says why.
func TestRetryAfterBeyondBudgetFailsFast(t *testing.T) {
	t.Parallel()
	srv, calls := retryServer(t, 5, 429, map[string]string{"Retry-After": "3600"}, `{"error":{"type":"rate_limit_error","message":"hour"}}`)
	p, _ := NewAnthropic(ProviderConfig{Name: "anthropic", APIKey: "k", BaseURL: srv.URL, Model: "m"})
	ctx := WithRetryNotifier(context.Background(), func(i RetryInfo) { t.Errorf("waited: %+v", i) })
	_, err := p.Complete(ctx, Request{})
	if err == nil || !errors.Is(err, ErrRateLimited) || err.Error() != "anthropic accepts no more requests for now (HTTP 429). It asks to wait 1h. Send it again then, or pick another model with /model. anthropic says: hour" {
		t.Fatalf("err %v", err)
	}
	if n := atomic.LoadInt32(calls); n != 1 {
		t.Fatalf("%d calls", n)
	}
}

// S45-4: client errors are not retried.
func TestNoRetryOnClientErrors(t *testing.T) {
	t.Parallel()
	for _, status := range []int{400, 401} {
		srv, calls := retryServer(t, 5, status, nil, `{"error":{"type":"invalid_request_error","message":"no"}}`)
		p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "m"})
		if _, err := p.Complete(context.Background(), Request{}); err == nil {
			t.Fatalf("%d: no error", status)
		}
		if atomic.LoadInt32(calls) != 1 {
			t.Fatalf("%d retried: %d calls", status, atomic.LoadInt32(calls))
		}
	}
}

// S45-5: cancelling during a wait returns promptly.
func TestRetryWaitCancels(t *testing.T) {
	t.Parallel()
	srv, _ := retryServer(t, 5, 429, map[string]string{"Retry-After": "30"}, `{}`)
	p, _ := NewOpenAI(ProviderConfig{BaseURL: srv.URL, Model: "m"})
	steadytest.Within(t, "a cancelled wait of 30 s", time.Second, func() {
		ctx, cancel := context.WithCancel(context.Background())
		ctx = WithRetryNotifier(ctx, func(RetryInfo) { go cancel() })
		if _, err := p.Complete(ctx, Request{}); err == nil {
			t.Fatal("expected an error")
		}
	})
}

// S45-6 and header parsing: jitter spreads waits; reset headers parse.
func TestRetryBackoffAndHeaders(t *testing.T) {
	t.Parallel()
	p := retryPolicy{base: time.Second, cap: 32 * time.Second}
	lo, hi := time.Hour, time.Duration(0)
	for i := 0; i < 200; i++ {
		d := p.backoff(1)
		lo, hi = min(lo, d), max(hi, d)
	}
	if lo < 500*time.Millisecond || hi > time.Second || hi-lo < 200*time.Millisecond {
		t.Fatalf("jitter range %s..%s", lo, hi)
	}
	if d := p.backoff(30); d > 32*time.Second {
		t.Fatalf("cap %s", d)
	}
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	h := http.Header{}
	h.Set("anthropic-ratelimit-tokens-reset", now.Add(7*time.Second).Format(time.RFC3339))
	if d := retryAfter(429, h, now); d != 7*time.Second {
		t.Fatalf("anthropic reset %s", d)
	}
	h = http.Header{}
	h.Set("x-ratelimit-reset-requests", "1.5s")
	h.Set("x-ratelimit-reset-tokens", "6m0s")
	if d := retryAfter(429, h, now); d != 6*time.Minute {
		t.Fatalf("openai reset %s", d)
	}
	// A failing server sends them too; waiting for them would end the retries.
	if d := retryAfter(500, h, now); d != 0 {
		t.Fatalf("reset of a 500 %s", d)
	}
	h = http.Header{}
	h.Set("Retry-After", now.Add(9*time.Second).Format(http.TimeFormat))
	if d := retryAfter(429, h, now); d != 9*time.Second {
		t.Fatalf("http date %s", d)
	}
}

// A refusal says how long the provider asks to wait, not which variable
// bounds that; an overloaded one comes with the host to ask.
func TestRetryWords(t *testing.T) {
	for d, want := range map[time.Duration]string{
		time.Hour: "1h", 90 * time.Minute: "1h30m", 10 * time.Minute: "10m", 61 * time.Second: "1m1s", 30 * time.Second: "30s", 400 * time.Millisecond: "1s", 2*time.Hour + 5*time.Second: "2h0m5s",
	} {
		if got := waitWords(d); got != want {
			t.Errorf("%s: %q, want %q", d, got, want)
		}
	}
	err := withGaveUp(errors.New("HTTP 503"), errRetryWait{wait: time.Hour})
	if got := err.Error(); got != "HTTP 503 (it asks to wait 1h)" {
		t.Errorf("another error: %q", got)
	}
	srv, _ := retryServer(t, 1, 529, nil, `{}`)
	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "m"})
	host := ""
	ctx, cancel := context.WithCancel(WithRetryNotifier(context.Background(), func(i RetryInfo) { host = i.Host }))
	defer cancel()
	_, _ = p.Complete(ctx, Request{})
	if host != strings.TrimPrefix(srv.URL, "http://") {
		t.Errorf("host %q of %s", host, srv.URL)
	}
}
