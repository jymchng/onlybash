package model

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Gemini refuses the result of a call whose signature does not come back, as
// its documentation says; this stand-in does so too.
func TestGeminiSignatures(t *testing.T) {
	const signature = `{"google":{"thought_signature":"SIG+A=="}}`
	var last map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/openai/chat/completions" || r.Header.Get("Authorization") != "Bearer the-key" {
			t.Errorf("%s %v", r.URL.Path, r.Header)
		}
		last = nil
		_ = json.NewDecoder(r.Body).Decode(&last)
		for _, m := range last["messages"].([]any) {
			calls, _ := m.(map[string]any)["tool_calls"].([]any)
			if len(calls) > 0 && calls[0].(map[string]any)["extra_content"] == nil {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `[{"error":{"code":400,"message":"Function call is missing a thought_signature in functionCall parts.","status":"INVALID_ARGUMENT"}}]`)
				return
			}
		}
		if last["stream"] != true {
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"bash","arguments":"{}"},"extra_content":`+signature+`}]},"finish_reason":"tool_calls"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		// Two calls at once: both have the number 0, the first is signed.
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\"ls\"}"},"extra_content":`+signature+`}]}}]}`+"\n\n"+
			`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"b","type":"function","function":{"name":"bash","arguments":"{\"command\":\"pwd\"}"}}]}}]}`+"\n\n"+
			`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	cfg := ProviderConfig{Name: "gemini", Wire: WireOpenAI, BaseURL: srv.URL + "/v1beta/openai", ExactBaseURL: true, APIKey: "the-key"}
	p, err := NewFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Model: "gemini-x", Messages: []Message{{Role: RoleUser, Content: "look"}}}
	out, err := p.(StreamingProvider).CompleteStream(context.Background(), req, StreamHandler{Text: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	calls := out.Message.ToolCalls
	if len(calls) != 2 || calls[0].Extra != signature || calls[1].Extra != "" || calls[0].Name != "bash" || calls[1].Arguments != `{"command":"pwd"}` {
		t.Fatalf("%+v", calls)
	}
	// Kept with the conversation, and sent back as it came.
	kept, _ := json.Marshal(out.Message)
	var again Message
	_ = json.Unmarshal(kept, &again)
	req.Messages = append(req.Messages, again, Message{Role: RoleTool, ToolCallID: "a", Content: "x"}, Message{Role: RoleTool, ToolCallID: "b", Content: "y"})
	if out, err = p.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if out.Message.ToolCalls[0].Extra != signature {
		t.Errorf("%+v", out.Message.ToolCalls)
	}
	sent, _ := json.Marshal(last["messages"])
	if strings.Count(string(sent), `"thought_signature":"SIG+A=="`) != 1 || strings.Contains(string(sent), "skip_") {
		t.Errorf("%s", sent)
	}
	// Calls of another model are marked as such.
	again.ToolCalls = []ToolCall{{ID: "a", Name: "bash", Arguments: "{}"}, {ID: "b", Name: "bash", Arguments: "{}"}}
	req.Messages[1] = again
	if _, err := p.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	sent, _ = json.Marshal(last["messages"])
	if strings.Count(string(sent), "skip_thought_signature_validator") != 1 {
		t.Errorf("%s", sent)
	}
	// Another provider does not get what it may refuse.
	again.ToolCalls[0].Extra = signature
	o, _ := NewOpenAI(ProviderConfig{Name: "openai", BaseURL: "https://api.openai.com/v1"})
	body, _ := json.Marshal(o.buildRequest(Request{Model: "m", Messages: []Message{again}}))
	if strings.Contains(string(body), "extra_content") {
		t.Errorf("%s", body)
	}
}
