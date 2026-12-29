package model

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Card #515: showThinkingSummaries. Only a model that thinks anyway is asked
// for a summary, which is kept for the person and not sent back.
func TestThinkingSummary(t *testing.T) {
	t.Parallel()
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = w.Write([]byte(`{"content":[{"type":"thinking","thinking":"First this.","signature":"s"},{"type":"thinking","thinking":"Then that.","signature":"s"},{"type":"text","text":"ok"}]}`))
	}))
	defer srv.Close()
	ask := func(replay ReplayStyle, req Request) *Response {
		t.Helper()
		if len(req.Messages) == 0 {
			req.Messages = []Message{{Role: RoleUser, Content: "x"}}
		}
		out, err := newAnthropicTest(t, srv.URL, replay).Complete(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	const summarized = `"thinking":{"display":"summarized","type":"adaptive"}`
	for name, want := range map[string]bool{"claude-opus-5-5": true, "claude-opus-5": true, "claude-sonnet-5": true, "claude-haiku-5-5": true, "claude-fable-5-1": true,
		"claude-opus-4-8": false, "claude-sonnet-4-6": false, "claude-haiku-4-5": false, "other": false} {
		if ask("", Request{Model: name, ThinkingSummary: true}); strings.Contains(body, summarized) != want || !want && strings.Contains(body, `"thinking"`) {
			t.Errorf("%s: %s", name, body)
		}
		if ask("", Request{Model: name}); strings.Contains(body, `"thinking"`) {
			t.Errorf("%s was not asked for: %s", name, body)
		}
	}
	if ask("", Request{Model: "claude-opus-5", ThinkingSummary: true, NoThinking: true}); !strings.Contains(body, `"thinking":{"type":"disabled"}`) {
		t.Errorf("thinking is off: %s", body)
	}
	if out := ask("", Request{Model: "claude-opus-5"}); out.Message.Reasoning != nil {
		t.Errorf("kept unasked: %+v", out.Message.Reasoning)
	}
	out := ask("", Request{Model: "claude-opus-5", ThinkingSummary: true})
	r := out.Message.Reasoning
	if r == nil || r.Summary != "First this.\n\nThen that." || r.Native != nil || r.Size() != 0 {
		t.Fatalf("kept: %+v", r)
	}
	ask("", Request{Model: "claude-opus-5", ThinkingSummary: true, Messages: []Message{{Role: RoleUser, Content: "x"}, out.Message, {Role: RoleUser, Content: "y"}}})
	if strings.Contains(body, "First this") {
		t.Errorf("sent back: %s", body)
	}
	if r := ask(ReplayThinking, Request{Model: "claude-opus-5", ThinkingSummary: true}).Message.Reasoning; r == nil || r.Summary != "" || len(r.Native) == 0 {
		t.Errorf("replayed blocks: %+v", r)
	}
}
