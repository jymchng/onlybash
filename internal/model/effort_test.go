package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// hasEffort reports whether a request body carries an effort, in any of the
// three APIs' fields.
func hasEffort(body map[string]any) bool {
	for _, k := range []string{"output_config", "reasoning_effort", "reasoning"} {
		if _, ok := body[k]; ok {
			return true
		}
	}
	return false
}

// A server that refuses the effort field is asked once more without it, and
// is not sent one for that model again. Any other refusal is final (card
// #321).
func TestRefusedEffort(t *testing.T) {
	for _, c := range []struct {
		wire Wire
		name string // what the server calls the field
	}{{WireAnthropic, "output_config"}, {WireOpenAI, "reasoning_effort"}, {WireCodex, "reasoning.effort"}} {
		for _, stream := range []bool{false, true} {
			refusal := "Unsupported parameters: " + c.name
			always := false // refuse a request without an effort too
			var sent []bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				var body map[string]any
				_ = json.Unmarshal(raw, &body)
				sent = append(sent, hasEffort(body))
				w.Header().Set("Content-Type", "application/json")
				if always || hasEffort(body) {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": "invalid_request_error", "message": refusal}})
					return
				}
				_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"pong"}],"stop_reason":"end_turn","choices":[{"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],"output":[{"type":"message","content":[{"type":"output_text","text":"pong"}]}]}`)
			}))
			build := func(efforts []string) StreamingProvider {
				p, err := NewFromConfig(ProviderConfig{Name: "gw", Wire: c.wire, BaseURL: srv.URL, APIKey: "k", Model: "m", Reasoning: ReasoningConfig{Efforts: efforts},
					TokenSource: func(context.Context) (string, string, error) { return "t", "a", nil }})
				if err != nil {
					t.Fatal(err)
				}
				return p.(StreamingProvider)
			}
			h := StreamHandler{}
			if stream {
				h.Text = func(string) {}
			}
			p := build(nil)
			ask := func(p StreamingProvider, model string) (*Response, error) {
				sent = nil
				return p.CompleteStream(context.Background(), Request{Model: model, Effort: "low", Messages: []Message{{Role: RoleUser, Content: "ping"}}}, h)
			}
			want := func(step string, resp *Response, err error, dropped bool, requests ...bool) {
				t.Helper()
				if err != nil || resp.Message.Content != "pong" || (resp.EffortRefused != nil) != dropped {
					t.Fatalf("%s, stream %v, %s: %+v, %v", c.wire, stream, step, resp, err)
				}
				if len(sent) != len(requests) {
					t.Fatalf("%s, stream %v, %s: requests with an effort: %v, want %v", c.wire, stream, step, sent, requests)
				}
				for i := range sent {
					if sent[i] != requests[i] {
						t.Fatalf("%s, stream %v, %s: requests with an effort: %v, want %v", c.wire, stream, step, sent, requests)
					}
				}
			}
			resp, err := ask(p, "m")
			want("first", resp, err, true, true, false)
			resp, err = ask(p, "m")
			want("again", resp, err, true, false)
			resp, err = ask(build(nil), "m") // built anew, as after a change of settings
			want("rebuilt", resp, err, true, false)
			resp, err = ask(p, "other")
			want("another model", resp, err, true, true, false)
			resp, err = ask(build([]string{}), "third")
			want("efforts empty", resp, err, false, false)

			always, refusal = true, "messages: something else is wrong"
			if _, err = ask(p, "fourth"); err == nil || !strings.Contains(err.Error(), refusal) {
				t.Fatalf("%s: another refusal: %v", c.wire, err)
			}
			for _, had := range sent {
				if !had {
					t.Fatalf("%s: another refusal was sent again without the effort: %v", c.wire, sent)
				}
			}
			srv.Close()
		}
	}
}
