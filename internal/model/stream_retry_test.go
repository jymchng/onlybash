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
)

const anthropicOK = `event: message_start
data: {"type":"message_start","message":{"id":"m1","model":"test-model","role":"assistant","usage":{"input_tokens":3}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}

data: {"type":"message_stop"}

`

// The upstream error seen live: an api_error event in the middle of the
// stream. The turn must be sent again, not fail.
const anthropicWSReset = `event: message_start
data: {"type":"message_start","message":{"id":"m0","model":"test-model","role":"assistant","usage":{"input_tokens":3}}}

event: error
data: {"type":"error","error":{"type":"api_error","message":"WebSocket stream error: IO error: Connection reset by peer (os error 104)"}}

`

func fastStreamRetries(t *testing.T) {
	t.Helper()
	old := streamBackoff
	streamBackoff = func(int) int { return 1 }
	t.Cleanup(func() { streamBackoff = old })
}

func anthropicServer(t *testing.T, bodies ...string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(calls.Add(1)) - 1
		body := bodies[min(n, len(bodies)-1)]
		w.Header().Set("Content-Type", "text/event-stream")
		if body == "reset" {
			// Close the connection mid-stream.
			fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\"}}\n\n")
			w.(http.Flusher).Flush()
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Fatal("no hijacker")
			}
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestAnthropicRetriesWebSocketStreamError(t *testing.T) {
	fastStreamRetries(t)
	srv, calls := anthropicServer(t, anthropicWSReset, anthropicOK)
	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "test-model"})
	resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if err != nil {
		t.Fatalf("stream api_error was not retried: %v", err)
	}
	if resp.Message.Content != "hello" || calls.Load() != 2 {
		t.Fatalf("content %q after %d calls", resp.Message.Content, calls.Load())
	}
}

func TestAnthropicRetriesConnectionClosedMidStream(t *testing.T) {
	fastStreamRetries(t)
	srv, calls := anthropicServer(t, "reset", anthropicOK)
	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "test-model"})
	resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if err != nil || resp.Message.Content != "hello" || calls.Load() != 2 {
		t.Fatalf("mid-stream close not retried: %v (calls %d)", err, calls.Load())
	}
}

// When every attempt fails the error is reported, after a bounded number of
// attempts.
func TestAnthropicStreamRetriesAreBounded(t *testing.T) {
	fastStreamRetries(t)
	srv, calls := anthropicServer(t, anthropicWSReset)
	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "test-model"})
	_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "Connection reset by peer") || !errors.Is(err, ErrTransient) {
		t.Fatalf("err = %v", err)
	}
	if got := int(calls.Load()); got != streamRetryAttempts() {
		t.Fatalf("attempts = %d, want %d", got, streamRetryAttempts())
	}
}

// A request error (invalid_request_error) is not retried.
func TestAnthropicRequestErrorEventNotRetried(t *testing.T) {
	fastStreamRetries(t)
	bad := "data: {\"type\":\"error\",\"error\":{\"type\":\"invalid_request_error\",\"message\":\"bad\"}}\n\n"
	srv, calls := anthropicServer(t, bad, anthropicOK)
	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "test-model"})
	if _, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}); err == nil || calls.Load() != 1 {
		t.Fatalf("err %v after %d calls; want one failed call", err, calls.Load())
	}
}

// Overloaded is retried; once retries run out it is still a rate limit.
func TestAnthropicOverloadedRetriedThenRateLimited(t *testing.T) {
	fastStreamRetries(t)
	over := "data: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}}\n\n"
	srv, calls := anthropicServer(t, over)
	p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "test-model"})
	_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if !errors.Is(err, ErrRateLimited) || !errors.Is(err, ErrUnavailable) || int(calls.Load()) != streamRetryAttempts() {
		t.Fatalf("err %v after %d calls", err, calls.Load())
	}
}

// A Responses API error event that describes a broken upstream stream is
// retried; a request error is not.
func TestTransientStreamMessage(t *testing.T) {
	if !transientStreamMessage("WebSocket stream error: IO error: Connection reset by peer (os error 104)") {
		t.Fatal("reset not classed transient")
	}
	if transientStreamMessage("model not found") {
		t.Fatal("a request error classed transient")
	}
}
