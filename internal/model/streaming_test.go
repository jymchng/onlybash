package model

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type collected struct {
	deltas   []string
	restarts int
}

func (c *collected) handler() StreamHandler {
	return StreamHandler{Text: func(s string) { c.deltas = append(c.deltas, s) }, Restart: func() { c.restarts++; c.deltas = nil }}
}

const anthropicThree = `data: {"type":"message_start","message":{"id":"m1","model":"test-model","role":"assistant","usage":{"input_tokens":3}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hel"}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"lo, "}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"world"}}

data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"t1","name":"bash","input":{}}}

data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"ls\"}"}}

data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}

data: {"type":"message_stop"}

`

// PRD-005: Anthropic passes each text_delta on as it arrives (never the
// tool-call JSON) and returns the same Response as Complete.
func TestAnthropicCompleteStreamPassesTextDeltas(t *testing.T) {
	srv, _ := anthropicServer(t, anthropicThree)
	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "test-model"})
	req := Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}
	var c collected
	streamed, err := p.CompleteStream(context.Background(), req, c.handler())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.deltas, "|") != "Hel|lo, |world" {
		t.Fatalf("deltas %q", c.deltas)
	}
	whole, err := p.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(streamed) != fmt.Sprint(whole) || streamed.Message.Content != "Hello, world" || len(streamed.Message.ToolCalls) != 1 {
		t.Fatalf("streamed %+v\nwhole %+v", streamed, whole)
	}
}

// A stream that breaks after some text is sent again; the receiver is told
// to drop the first attempt's text, so nothing is shown twice.
func TestAnthropicRetryAfterTextRestartsTheStream(t *testing.T) {
	fastStreamRetries(t)
	broken := strings.Replace(anthropicThree, `data: {"type":"message_delta"`, `event: error
data: {"type":"error","error":{"type":"api_error","message":"WebSocket stream error: IO error: Connection reset by peer (os error 104)"}}

data: {"type":"message_delta"`, 1)
	srv, calls := anthropicServer(t, broken, anthropicThree)
	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "test-model"})
	var c collected
	resp, err := p.CompleteStream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, c.handler())
	if err != nil || calls.Load() != 2 {
		t.Fatalf("err %v after %d calls", err, calls.Load())
	}
	if c.restarts != 1 || strings.Join(c.deltas, "") != "Hello, world" || resp.Message.Content != "Hello, world" {
		t.Fatalf("restarts %d, deltas %q, content %q", c.restarts, c.deltas, resp.Message.Content)
	}
}

func openAIServer(t *testing.T, handle func(w http.ResponseWriter, body string, n int)) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		handle(w, string(b), int(calls.Add(1)))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

const openAISSE = `data: {"model":"gpt-x","choices":[{"index":0,"delta":{"role":"assistant","content":"Hi"}}]}

data: {"model":"gpt-x","choices":[{"index":0,"delta":{"content":" there"}}]}

data: {"model":"gpt-x","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"bash","arguments":"{\"comm"}}]}}]}

data: {"model":"gpt-x","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"and\":\"ls\"}"}}]}}]}

data: {"model":"gpt-x","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: {"model":"gpt-x","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":4,"prompt_tokens_details":{"cached_tokens":2}}}

data: [DONE]

`

func TestOpenAICompleteStreamDeltasAndToolCalls(t *testing.T) {
	srv, _ := openAIServer(t, func(w http.ResponseWriter, body string, _ int) {
		if !strings.Contains(body, `"stream":true`) || !strings.Contains(body, `"include_usage":true`) {
			t.Errorf("not a stream request: %s", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, openAISSE)
	})
	p, _ := NewOpenAI(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "gpt-x"})
	var c collected
	resp, err := p.CompleteStream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, c.handler())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.deltas, "|") != "Hi| there" || resp.Message.Content != "Hi there" {
		t.Fatalf("deltas %q content %q", c.deltas, resp.Message.Content)
	}
	if len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].ID != "call_1" || resp.Message.ToolCalls[0].Arguments != `{"command":"ls"}` || resp.StopReason != "tool_use" {
		t.Fatalf("tool calls %+v stop %q", resp.Message.ToolCalls, resp.StopReason)
	}
	if resp.Usage.OutputTokens != 4 || resp.Usage.CacheRead != 2 {
		t.Fatalf("usage %+v", resp.Usage)
	}
}

// Complete (no handler) never asks for a stream, so gateways see the same
// request as before.
func TestOpenAICompleteDoesNotStream(t *testing.T) {
	srv, _ := openAIServer(t, func(w http.ResponseWriter, body string, _ int) {
		if strings.Contains(body, `"stream"`) {
			t.Errorf("Complete asked for a stream: %s", body)
		}
		fmt.Fprint(w, `{"model":"gpt-x","choices":[{"message":{"role":"assistant","content":"whole"},"finish_reason":"stop"}]}`)
	})
	p, _ := NewOpenAI(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "gpt-x"})
	if resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}); err != nil || resp.Message.Content != "whole" {
		t.Fatalf("%v %+v", err, resp)
	}
}

// A gateway that ignores "stream" (one JSON body) or refuses it (400) still
// works; the text is passed on once.
func TestOpenAIStreamFallbacks(t *testing.T) {
	json := `{"model":"gpt-x","choices":[{"message":{"role":"assistant","content":"whole"},"finish_reason":"stop"}]}`
	srv, _ := openAIServer(t, func(w http.ResponseWriter, _ string, _ int) { fmt.Fprint(w, json) })
	p, _ := NewOpenAI(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "gpt-x"})
	var c collected
	if resp, err := p.CompleteStream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, c.handler()); err != nil || resp.Message.Content != "whole" || strings.Join(c.deltas, "") != "whole" {
		t.Fatalf("ignored stream: %v %+v %q", err, resp, c.deltas)
	}
	srv2, calls := openAIServer(t, func(w http.ResponseWriter, body string, _ int) {
		if strings.Contains(body, `"stream":true`) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"unknown parameter stream_options"}}`)
			return
		}
		fmt.Fprint(w, json)
	})
	p2, _ := NewOpenAI(ProviderConfig{APIKey: "k", BaseURL: srv2.URL, Model: "gpt-x"})
	if resp, err := p2.CompleteStream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, (&collected{}).handler()); err != nil || resp.Message.Content != "whole" || calls.Load() != 2 {
		t.Fatalf("refused stream: %v %+v after %d calls", err, resp, calls.Load())
	}
}

func TestCodexStreamPassesTextDeltas(t *testing.T) {
	body := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"Hel\"}\n\n" +
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"lo\"}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[]}}\n\n"
	var c collected
	st := &streamState{h: c.handler()}
	resp, err := parseCodexStream(strings.NewReader(body), "gpt-x", st)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.deltas, "|") != "Hel|lo" || resp.Message.Content != "Hello" {
		t.Fatalf("deltas %q content %q", c.deltas, resp.Message.Content)
	}
}
