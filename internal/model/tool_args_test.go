package model

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// argsClient is one wire client answering with a canned reply; body receives
// each request.
func argsClient(t *testing.T, kind, reply string, body *[]byte) Provider {
	t.Helper()
	ctype := "application/json"
	if !strings.HasPrefix(reply, "{") {
		ctype = "text/event-stream"
	}
	cfg := ProviderConfig{Name: kind, BaseURL: "http://llm.test", APIKey: "k", Model: "m",
		TokenSource: func(context.Context) (string, string, error) { return "tok", "acc", nil },
		HTTPClient: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			b, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			if body != nil {
				*body = b
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ctype}}, Body: io.NopCloser(strings.NewReader(reply)), Request: r}, nil
		})}}
	var p Provider
	var err error
	switch kind {
	case "openai":
		p, err = NewOpenAI(cfg)
	case "anthropic":
		p, err = NewAnthropic(cfg)
	default:
		p, err = NewCodex(cfg)
	}
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// S56-8: arguments that are not an object never go back to a provider;
// objects go back byte for byte.
func TestHistoryArgumentsOnTheWire(t *testing.T) {
	t.Parallel()
	replies := map[string]string{
		"openai":    `{"model":"m","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`,
		"anthropic": `{"model":"m","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`,
		"chatgpt":   `{"response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}}`,
	}
	for kind, reply := range replies {
		for args, want := range map[string]string{
			`{"b": 1,  "a":"x"}`: `{"b": 1,  "a":"x"}`,
			`{"command":"rm -rf`: `{}`,
			`["ls"]`:             `{}`,
			`"ls"`:               `{}`,
			`null`:               `{}`,
			``:                   `{}`,
		} {
			var body []byte
			p := argsClient(t, kind, reply, &body)
			_, err := p.Complete(context.Background(), Request{Messages: []Message{
				{Role: RoleUser, Content: "go"},
				{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c1", Name: "bash", Arguments: args}}},
				{Role: RoleTool, ToolCallID: "c1", Content: "x"},
			}})
			if err != nil {
				t.Fatalf("%s %q: %v", kind, args, err)
			}
			field := `"arguments":`
			quoted, _ := json.Marshal(want)
			if kind == "anthropic" {
				// The input is an object in the body; encoding/json compacts it.
				field, quoted = `"input":`, compactJSON(json.RawMessage(want))
			}
			if !strings.Contains(string(body), field+string(quoted)) {
				t.Errorf("%s %q: want %s%s in %s", kind, args, field, quoted, body)
			}
		}
	}
}

func sseBody(events ...string) string {
	var b strings.Builder
	for _, e := range events {
		fmt.Fprintf(&b, "data: %s\n\n", e)
	}
	return b.String()
}

// S56-9: a reply the output limit ended says so, and keeps what there is of
// the cut-off call's arguments.
func TestCutOffCall(t *testing.T) {
	t.Parallel()
	const part = `{"command":"echo`
	esc := `{\"command\":\"echo`
	anthropicStream := func(deltas ...string) string {
		ev := []string{
			`{"type":"message_start","message":{"model":"m","role":"assistant","usage":{"input_tokens":5}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"c0","name":"bash","input":{}}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"ls\"}"}}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"c1","name":"bash","input":{}}}`,
		}
		for _, d := range deltas {
			ev = append(ev, `{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"`+d+`"}}`)
		}
		return sseBody(append(ev, `{"type":"message_delta","delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":9}}`, `{"type":"message_stop"}`)...)
	}
	for _, c := range []struct{ name, kind, reply, args string }{
		{"openai whole", "openai", `{"model":"m","choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"bash","arguments":"` + esc + `"}}]},"finish_reason":"length"}]}`, part},
		{"openai stream", "openai", sseBody(
			`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"bash","arguments":"`+esc+`"}}]}}]}`,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"length"}]}`, `[DONE]`), part},
		{"chatgpt whole", "chatgpt", `{"response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"function_call","name":"bash","call_id":"c1","arguments":"` + esc + `"}]}}`, part},
		{"chatgpt stream", "chatgpt", sseBody(
			`{"type":"response.output_item.done","item":{"type":"function_call","name":"bash","call_id":"c1","arguments":"`+esc+`"}}`,
			`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`), part},
		{"chatgpt stream, text and a call without its done event", "chatgpt", sseBody(
			`{"type":"response.output_text.delta","delta":"Running it."}`,
			`{"type":"response.incomplete","response":{"status":"incomplete","output":[{"type":"message","content":[{"type":"output_text","text":"Running it."}]},{"type":"function_call","name":"bash","call_id":"c1","arguments":"`+esc+`"}]}}`), part},
		{"anthropic stream", "anthropic", anthropicStream(esc), part},
		{"anthropic stream, nothing arrived", "anthropic", anthropicStream(), ""},
		{"anthropic whole, placeholder", "anthropic", `{"model":"m","role":"assistant","content":[{"type":"tool_use","id":"c1","name":"bash","input":{}}],"stop_reason":"max_tokens"}`, ""},
	} {
		p := argsClient(t, c.kind, c.reply, nil)
		req := Request{Messages: []Message{{Role: RoleUser, Content: "go"}}}
		resp, err := p.Complete(context.Background(), req)
		if strings.Contains(c.name, "stream") {
			resp, err = p.(StreamingProvider).CompleteStream(context.Background(), req, StreamHandler{Text: func(string) {}})
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		calls := resp.Message.ToolCalls
		if resp.StopReason != StopMaxTokens || len(calls) == 0 || calls[len(calls)-1].Arguments != c.args {
			t.Errorf("%s: stop %q calls %+v, want arguments %q", c.name, resp.StopReason, calls, c.args)
		}
		if len(calls) == 2 && calls[0].Arguments != `{"command":"ls"}` {
			t.Errorf("%s: the complete call changed: %+v", c.name, calls[0])
		}
		if strings.Contains(c.name, "text and") && resp.Message.Content != "Running it." {
			t.Errorf("%s: text %q", c.name, resp.Message.Content)
		}
	}
}

// A complete call without arguments still has {} when nothing was cut off.
func TestAnthropicCallWithoutArguments(t *testing.T) {
	t.Parallel()
	resp, err := argsClient(t, "anthropic", sseBody(
		`{"type":"message_start","message":{"model":"m","role":"assistant"}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"c1","name":"list","input":{}}}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`, `{"type":"message_stop"}`), nil).
		Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "go"}}})
	if err != nil || resp.StopReason != "tool_use" || resp.Message.ToolCalls[0].Arguments != "{}" {
		t.Fatalf("%v %+v", err, resp)
	}
}
