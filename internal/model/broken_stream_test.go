package model

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Card #459: a stream that breaks off. "RESET" in a body cuts the connection
// there, "SILENT" keeps it open and sends nothing more.
const (
	anthropicText = `data: {"type":"message_start","message":{"id":"m1","role":"assistant","usage":{"input_tokens":3}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}

`
	anthropicHalfCall = anthropicText + `data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"c1","name":"bash","input":{}}}

data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"comm"}}

`
	anthropicFinished = anthropicText + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}

`
	openAIText = `data: {"choices":[{"index":0,"delta":{"content":"hello"}}]}

`
	openAIHalfCall = openAIText + `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"bash","arguments":"{\"comm"}}]}}]}

`
	openAIFinished = openAIText + `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

`
	codexText = `data: {"type":"response.output_text.delta","delta":"hello"}

`
	codexCall = codexText + `data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"c1","name":"bash","arguments":"{}"}}

`
	codexFinished = codexText + `data: {"type":"response.completed","response":{"status":"completed"}}

`
)

func breakingProvider(t *testing.T, wire Wire, bodies ...string) (StreamingProvider, *atomic.Int32) {
	t.Helper()
	fastStreamRetries(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := bodies[min(int(calls.Add(1)), len(bodies))-1]
		w.Header().Set("Content-Type", "text/event-stream")
		text, silent := strings.CutSuffix(body, "SILENT")
		text, reset := strings.CutSuffix(text, "RESET")
		fmt.Fprint(w, text)
		w.(http.Flusher).Flush()
		if silent {
			<-r.Context().Done()
		}
		if reset {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	p, err := NewFromConfig(ProviderConfig{Name: "p", Wire: wire, APIKey: "k", Model: "m", BaseURL: srv.URL,
		TokenSource: func(context.Context) (string, string, error) { return "token", "account", nil }})
	if err != nil {
		t.Fatal(err)
	}
	return p.(StreamingProvider), &calls
}

func TestAnswerThatBreaksOff(t *testing.T) {
	for _, c := range []struct {
		name   string
		wire   Wire
		first  string
		second string
		calls  int32
	}{
		{"anthropic, in the text", WireAnthropic, anthropicText + "RESET", anthropicOK, 2},
		{"anthropic, in a call", WireAnthropic, anthropicHalfCall + "RESET", anthropicOK, 2},
		{"anthropic, in a call, closed in good order", WireAnthropic, anthropicHalfCall, anthropicOK, 2},
		{"anthropic, after the whole answer", WireAnthropic, anthropicFinished + "RESET", "", 1},
		{"anthropic, without the end marker", WireAnthropic, anthropicFinished, "", 1},
		{"openai, in the text", WireOpenAI, openAIText + "RESET", openAIFinished, 2},
		{"openai, in a call", WireOpenAI, openAIHalfCall + "RESET", openAIFinished, 2},
		{"openai, in a call, closed in good order", WireOpenAI, openAIHalfCall, openAIFinished, 2},
		{"openai, after the whole answer", WireOpenAI, openAIFinished + "RESET", "", 1},
		{"codex, in the text", WireCodex, codexText + "RESET", codexFinished, 2},
		{"codex, in the text, closed in good order", WireCodex, codexText, codexFinished, 2},
		{"codex, after a call", WireCodex, codexCall, codexFinished, 2},
		{"codex, after the whole answer", WireCodex, codexFinished + "RESET", "", 1},
		{"codex, a gateway's end marker", WireCodex, codexText + "data: [DONE]\n\n", "", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, calls := breakingProvider(t, c.wire, c.first, c.second)
			var got collected
			resp, err := p.CompleteStream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, got.handler())
			if err != nil {
				t.Fatal(err)
			}
			if resp.Message.Content != "hello" || len(resp.Message.ToolCalls) != 0 || calls.Load() != c.calls {
				t.Fatalf("%q, calls %+v after %d requests, want %d", resp.Message.Content, resp.Message.ToolCalls, calls.Load(), c.calls)
			}
		})
	}
}

// When no try brings the whole answer, the error says it in words.
func TestAnswerThatAlwaysBreaksOff(t *testing.T) {
	old := streamIdleTimeout
	streamIdleTimeout = 300 * time.Millisecond
	t.Cleanup(func() { streamIdleTimeout = old })
	t.Setenv("ONLYBASH_MAX_RETRIES", "1")
	for _, c := range []struct {
		wire      Wire
		body, why string
	}{
		{WireAnthropic, anthropicText + "SILENT", "nothing came for 300ms"},
		{WireOpenAI, openAIText + "SILENT", "nothing came for 300ms"},
		{WireCodex, codexText + "SILENT", "nothing came for 300ms"},
		{WireAnthropic, anthropicText + "RESET", "the connection was closed"},
		{WireOpenAI, openAIText, "the server ended it before it was whole"},
	} {
		p, calls := breakingProvider(t, c.wire, c.body)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_, err := p.CompleteStream(ctx, Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, (&collected{}).handler())
		cancel()
		want := "The provider's answer broke off: " + c.why + " (2 tries). Check the network, or pick another model with /model."
		if err == nil || err.Error() != want || !errors.Is(err, ErrTransient) || calls.Load() != 2 {
			t.Errorf("%s: %v after %d requests", c.wire, err, calls.Load())
		}
	}
}
