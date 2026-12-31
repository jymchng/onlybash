package model

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// scriptedServer answers each request with the next reply, as SSE when the
// reply starts with "data:" or "event:", and keeps the decoded bodies.
type scriptedServer struct {
	*httptest.Server
	replies []string
	bodies  []map[string]any
	raw     []string
	// check may refuse a request with a 400.
	check func(body map[string]any) error
}

func newScripted(t *testing.T, replies ...string) *scriptedServer {
	t.Helper()
	s := &scriptedServer{replies: replies}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw json.RawMessage
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			t.Error(err)
		}
		_ = json.Unmarshal(raw, &body)
		s.bodies, s.raw = append(s.bodies, body), append(s.raw, string(raw))
		if s.check != nil {
			if err := s.check(body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprintf(w, `{"error":{"message":%q}}`, err.Error())
				return
			}
		}
		if len(s.replies) == 0 {
			t.Error("more requests than replies")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		reply := s.replies[0]
		s.replies = s.replies[1:]
		if strings.HasPrefix(reply, "data:") || strings.HasPrefix(reply, "event:") {
			w.Header().Set("Content-Type", "text/event-stream")
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(s.Close)
	return s
}

func sse(events ...any) string {
	var b strings.Builder
	for _, e := range events {
		data, ok := e.(string)
		if !ok {
			raw, _ := json.Marshal(e)
			data = string(raw)
		}
		b.WriteString("data: " + data + "\n\n")
	}
	return b.String()
}

type obj = map[string]any

func delta(d obj) obj { return obj{"choices": []any{obj{"index": 0, "delta": d}}} }

func finish(reason string) obj {
	return obj{"choices": []any{obj{"index": 0, "delta": obj{}, "finish_reason": reason}}}
}

func callDelta(id string) obj {
	return delta(obj{"tool_calls": []any{obj{"index": 0, "id": id, "function": obj{"name": "bash", "arguments": "{}"}}}})
}

// needsReasoning refuses a request with tools whose assistant messages do not
// all carry reasoning_content, unless thinking is disabled.
func needsReasoning(body map[string]any) error {
	if th, _ := body["thinking"].(map[string]any); th["type"] == "disabled" || body["tools"] == nil {
		return nil
	}
	for _, m := range body["messages"].([]any) {
		msg := m.(map[string]any)
		if _, ok := msg["reasoning_content"].(string); msg["role"] == "assistant" && !ok {
			return fmt.Errorf("the reasoning_content in the thinking mode must be passed back to the API")
		}
	}
	return nil
}

var (
	bashTool = []ToolSchema{{Name: "bash", Parameters: obj{"type": "object"}}}
	deepseek = ReasoningConfig{Replay: ReplayContent, Efforts: []string{"low", "high", "max"}, Off: obj{"thinking": obj{"type": "disabled"}}}
)

func newOpenAITest(t *testing.T, url string, rc ReasoningConfig) *OpenAI {
	t.Helper()
	p, err := NewOpenAI(ProviderConfig{Name: "ds", BaseURL: url, Model: "m1", Reasoning: rc})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// converse makes one call per reply, feeding each assistant message back
// with a result for each of its calls.
func converse(t *testing.T, p StreamingProvider, n int, stream bool) ([]Message, []*Response) {
	t.Helper()
	msgs := []Message{{Role: RoleUser, Content: "go"}}
	var out []*Response
	for i := 0; i < n; i++ {
		h := StreamHandler{}
		if stream {
			h.Text = func(string) {}
		}
		resp, err := p.CompleteStream(context.Background(), Request{Messages: msgs, Tools: bashTool}, h)
		if err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
		out = append(out, resp)
		msgs = append(msgs, resp.Message)
		for _, c := range resp.Message.ToolCalls {
			msgs = append(msgs, Message{Role: RoleTool, ToolCallID: c.ID, Content: "ok"})
		}
		if len(resp.Message.ToolCalls) == 0 {
			msgs = append(msgs, Message{Role: RoleUser, Content: "more"})
		}
	}
	return msgs, out
}

// S55-1, S55-2: reasoning goes back byte for byte on every assistant
// message, streamed and whole.
func TestReasoningContentReplay(t *testing.T) {
	t.Parallel()
	texts := []string{
		"plain \"quotes\" \\ back\\u0041slash \n\t\u2028 <b>&</b> 漢字 🙂 \x00",
		strings.Repeat("é<&>🙂x", 200*1024/12+1),
		"", // the model thought nothing: still sent, as an empty string
		"last",
	}
	whole := func(r, id string) string {
		msg := obj{"role": "assistant", "reasoning_content": r, "content": "text"}
		if id != "" {
			msg["tool_calls"] = []any{obj{"id": id, "type": "function", "function": obj{"name": "bash", "arguments": "{}"}}}
		}
		raw, _ := json.Marshal(obj{"choices": []any{obj{"message": msg}}})
		return string(raw)
	}
	streamed := func(r, id string) string {
		var ev []any
		for rs := []rune(r); len(rs) > 0; {
			n := min(1000, len(rs))
			ev = append(ev, delta(obj{"reasoning_content": string(rs[:n]), "content": nil}))
			rs = rs[n:]
		}
		ev = append(ev, delta(obj{"reasoning_content": nil, "content": "text"}))
		if id != "" {
			ev = append(ev, callDelta(id))
		}
		return sse(append(ev, finish("stop"), "[DONE]")...)
	}
	for name, enc := range map[string]func(string, string) string{"whole": whole, "stream": streamed} {
		t.Run(name, func(t *testing.T) {
			srv := newScripted(t, enc(texts[0], "c1"), enc(texts[1], "c2"), enc(texts[2], ""), enc(texts[3], ""))
			srv.check = needsReasoning
			_, resps := converse(t, newOpenAITest(t, srv.URL, deepseek), 4, name == "stream")
			for i, r := range resps {
				if r.ReasoningOff != 0 || r.Message.Reasoning == nil || r.Message.Reasoning.Text != texts[i] {
					t.Fatalf("reply %d: reasoning not kept", i)
				}
				if got := *r.Message.Reasoning; got.Provider != "ds" || got.Model != "m1" {
					t.Fatalf("written by %q %q", got.Provider, got.Model)
				}
			}
			var sent []string
			for _, m := range srv.bodies[3]["messages"].([]any) {
				if msg := m.(map[string]any); msg["role"] == "assistant" {
					sent = append(sent, msg["reasoning_content"].(string))
				} else if _, ok := msg["reasoning_content"]; ok {
					t.Fatalf("reasoning on a %v message", msg["role"])
				}
			}
			if !reflect.DeepEqual(sent, texts[:3]) {
				t.Fatal("reasoning changed on the way back")
			}
		})
	}
}

// S55-3: a stream that restarts keeps only the second attempt's reasoning.
func TestReasoningStreamRestart(t *testing.T) {
	shortStreamBackoff(t)
	srv := newScripted(t,
		sse(delta(obj{"reasoning_content": "first try"}), delta(obj{"content": "he"})),
		sse(delta(obj{"reasoning_content": "second"}), delta(obj{"content": "hello"}), finish("stop"), "[DONE]"),
	)
	_, resps := converse(t, newOpenAITest(t, srv.URL, deepseek), 1, true)
	if m := resps[0].Message; m.Reasoning.Text != "second" || m.Content != "hello" {
		t.Fatalf("got %+v %+v", m, m.Reasoning)
	}

	srv = newScripted(t,
		sse(anthropicStream(obj{"type": "thinking", "thinking": "lost", "signature": "c2ln"})[:3]...),
		sse(anthropicStream(obj{"type": "thinking", "thinking": "kept", "signature": "c2ln"}, obj{"type": "text", "text": "hi"})...),
	)
	_, resps = converse(t, newAnthropicTest(t, srv.URL, ReplayThinking), 1, true)
	if r := resps[0].Message.Reasoning; r == nil || strings.Contains(string(r.Native), "lost") || !strings.Contains(string(r.Native), "kept") {
		t.Fatalf("got %+v", r)
	}
}

func shortStreamBackoff(t *testing.T) {
	old := streamBackoff
	streamBackoff = func(int) int { return 1 }
	t.Cleanup(func() { streamBackoff = old })
}

// S55-6: one assistant message without usable reasoning turns thinking off
// for the request and sends none of the rest.
func TestReasoningMissingTurnsThinkingOff(t *testing.T) {
	t.Parallel()
	kept := &Reasoning{Text: "SECRET", Provider: "ds", Model: "other-model"}
	history := func(second *Reasoning) []Message {
		return []Message{
			{Role: RoleUser, Content: "q"},
			{Role: RoleAssistant, Content: "a", Reasoning: kept},
			{Role: RoleUser, Content: "q2"},
			{Role: RoleAssistant, Content: "a2", Reasoning: second},
			{Role: RoleUser, Content: "q3"},
		}
	}
	reply := `{"choices":[{"message":{"content":"ok","reasoning_content":"new"}}]}`
	noOff := deepseek
	noOff.Off = nil
	cases := []struct {
		name     string
		rc       ReasoningConfig
		second   *Reasoning
		tools    []ToolSchema
		off      int
		thinking bool // the body holds the off fields
		effort   any
		sent     int // messages with reasoning_content
		keeps    bool
	}{
		{"old entry", deepseek, nil, bashTool, 1, true, nil, 0, false},
		{"other provider", deepseek, &Reasoning{Text: "SECRET", Provider: "x"}, bashTool, 1, true, nil, 0, false},
		{"same provider, other model", deepseek, kept, bashTool, 0, false, "max", 2, true},
		{"no off setting", noOff, nil, bashTool, 0, false, "max", 1, true},
		{"no tools", deepseek, nil, nil, 0, false, "max", 1, true},
		{"not asked for", ReasoningConfig{}, kept, bashTool, 0, false, "high", 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := newScripted(t, reply)
			resp, err := newOpenAITest(t, srv.URL, c.rc).Complete(context.Background(), Request{Messages: history(c.second), Tools: c.tools, Effort: "max"})
			if err != nil {
				t.Fatal(err)
			}
			body := srv.bodies[0]
			if resp.ReasoningOff != c.off || (body["thinking"] != nil) != c.thinking || body["reasoning_effort"] != c.effort {
				t.Fatalf("off %d, body %s", resp.ReasoningOff, srv.raw[0])
			}
			if n := strings.Count(srv.raw[0], "reasoning_content"); n != c.sent {
				t.Fatalf("%d messages with reasoning, want %d", n, c.sent)
			}
			if (resp.Message.Reasoning != nil) != c.keeps {
				t.Fatalf("kept %+v", resp.Message.Reasoning)
			}
		})
	}
}

// ONLYBASH_EXTRA_BODY still has the last word over the off fields.
func TestReasoningOffBeforeExtraBody(t *testing.T) {
	t.Setenv("ONLYBASH_EXTRA_BODY", `{"thinking":{"type":"enabled"}}`)
	srv := newScripted(t, `{"choices":[{"message":{"content":"ok"}}]}`)
	_, err := newOpenAITest(t, srv.URL, deepseek).Complete(context.Background(), Request{Tools: bashTool, Messages: []Message{{Role: RoleAssistant, Content: "old"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := srv.bodies[0]["thinking"].(map[string]any)["type"]; got != "enabled" {
		t.Fatalf("thinking %v", got)
	}
}

// A server that puts something other than a string in reasoning_content does
// not break the reply, whether or not reasoning is kept.
func TestReasoningContentOfAnotherType(t *testing.T) {
	t.Parallel()
	for _, rc := range []ReasoningConfig{{}, deepseek} {
		srv := newScripted(t,
			`{"choices":[{"message":{"content":"hi","reasoning_content":{"a":1}}}]}`,
			sse(delta(obj{"reasoning_content": []any{1}, "content": "hi"}), finish("stop"), "[DONE]"))
		for _, h := range []StreamHandler{{}, {Text: func(string) {}}} {
			resp, err := newOpenAITest(t, srv.URL, rc).CompleteStream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "q"}}}, h)
			if err != nil || resp.Message.Content != "hi" {
				t.Fatalf("%+v %v", resp, err)
			}
		}
	}
}

// S55-9: with a list only its levels pass unchanged; without one each does,
// since nothing is known of the provider (card #539).
func TestReasoningEfforts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, listed, plain string }{
		{"low", "low", "low"}, {"medium", "medium", "medium"}, {"high", "high", "high"},
		{"xhigh", "high", "xhigh"}, {"max", "max", "max"}, {"", "", ""}, {"own", "", "own"},
	} {
		if got := deepseek.effort(c.in); got != c.listed {
			t.Errorf("listed %q -> %q", c.in, got)
		}
		if got := (ReasoningConfig{}).effort(c.in); got != c.plain {
			t.Errorf("unlisted %q -> %q", c.in, got)
		}
	}
}

// Card #280: a level the model does not take falls to the nearest below, and
// a Claude that takes none gets none.
func TestTakenEffort(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		wire           Wire
		efforts        []string
		id, want, sent string
	}{
		{WireAnthropic, nil, "claude-opus-5-5", "max", "max"},
		{WireAnthropic, nil, "claude-sonnet-5", "xhigh", "xhigh"},
		{WireAnthropic, nil, "claude-opus-4-7", "xhigh", "xhigh"},
		{WireAnthropic, nil, "claude-opus-4-6", "xhigh", "high"},
		{WireAnthropic, nil, "us.anthropic.claude-sonnet-4-6-v1:0", "max", "max"},
		{WireAnthropic, nil, "claude-opus-4-5-20251101", "max", "high"},
		{WireAnthropic, nil, "claude-sonnet-4-5", "high", ""},
		{WireAnthropic, nil, "claude-opus-4-20250514", "high", ""},
		{WireAnthropic, nil, "claude-3-5-haiku-20241022", "low", ""},
		{WireAnthropic, nil, "claude-haiku-4-5", "low", ""},
		{WireAnthropic, nil, "another-model", "max", "max"},
		{WireOpenAI, []string{"xhigh"}, "gpt", "max", "xhigh"},
		{WireOpenAI, nil, "gpt", "max", "max"},
		{WireCodex, nil, "gpt", "xhigh", "xhigh"},
		{WireCodex, []string{"xhigh"}, "gpt", "max", "xhigh"},
		{WireOpenAI, nil, "gpt", "own", "own"},
		{WireAnthropic, nil, "claude-opus-5-5", "own", "own"},
		{WireAnthropic, nil, "claude-haiku-4-5", "own", ""},
		{WireOpenAI, []string{}, "gpt", "own", ""},
	} {
		if got := TakenEffort(c.wire, c.efforts, c.id, c.want); got != c.sent {
			t.Errorf("%s %s: %s -> %q, want %q", c.wire, c.id, c.want, got, c.sent)
		}
	}
	for in, want := range map[string]string{
		"claude-opus-5-5": "claude-opus-5-5", "claude-opus-4-6-20260101[1m]": "claude-opus-4-6",
		"anthropic/claude-opus-4.6": "claude-opus-4-6", "claude-opus-4-20250514": "claude-opus-4",
		"gpt-5.6-luna": "gpt-5.6-luna", "qwen3:8b": "qwen3:8b", "": "",
	} {
		if got := CanonicalName(in); got != want {
			t.Errorf("CanonicalName(%q) = %q, want %q", in, got, want)
		}
	}
	a := &Anthropic{cfg: ProviderConfig{Model: "claude-opus-4-6"}}
	raw, _ := json.Marshal(a.buildRequest(Request{Effort: "xhigh"}))
	if !strings.Contains(string(raw), `"output_config":{"effort":"high"}`) {
		t.Errorf("request: %s", raw)
	}
	raw, _ = json.Marshal(a.buildRequest(Request{Model: "claude-haiku-4-5", Effort: "low"}))
	if strings.Contains(string(raw), "output_config") {
		t.Errorf("a model without effort levels got one: %s", raw)
	}
}

func newAnthropicTest(t *testing.T, url string, replay ReplayStyle) *Anthropic {
	t.Helper()
	p, err := NewAnthropic(ProviderConfig{Name: "claude-gw", BaseURL: url, Model: "m1", APIKey: "k", Reasoning: ReasoningConfig{Replay: replay}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// anthropicStream is the event stream of a reply holding blocks.
func anthropicStream(blocks ...obj) []any {
	out := []any{obj{"type": "message_start", "message": obj{"model": "m1-dated", "role": "assistant"}}}
	for i, b := range blocks {
		start, deltas := obj{}, []obj{}
		for k, v := range b {
			start[k] = v
		}
		split := func(kind, field, s string) {
			half := len(s) / 2
			deltas = append(deltas, obj{"type": kind, field: s[:half]}, obj{"type": kind, field: s[half:]})
		}
		switch b["type"] {
		case "thinking":
			start["thinking"], start["signature"] = "", ""
			split("thinking_delta", "thinking", b["thinking"].(string))
			deltas = append(deltas, obj{"type": "signature_delta", "signature": b["signature"]})
		case "text":
			start["text"] = ""
			split("text_delta", "text", b["text"].(string))
		case "tool_use":
			start["input"] = obj{}
			raw, _ := json.MarshalIndent(b["input"], "", " ") // spacing the entry keeps
			split("input_json_delta", "partial_json", string(raw))
		}
		out = append(out, obj{"type": "content_block_start", "index": i, "content_block": start})
		for _, d := range deltas {
			out = append(out, obj{"type": "content_block_delta", "index": i, "delta": d})
		}
		out = append(out, obj{"type": "content_block_stop", "index": i})
	}
	return append(out, obj{"type": "message_delta", "delta": obj{"stop_reason": "tool_use"}}, obj{"type": "message_stop"})
}

func claudeBlocks() []obj {
	return []obj{
		{"type": "thinking", "thinking": "I <must> look & \"see\"", "signature": "c2lnMQ=="},
		{"type": "redacted_thinking", "data": "b3BhcXVl"},
		{"type": "text", "text": "Looking <now>."},
		{"type": "thinking", "thinking": "", "signature": "c2lnMg=="}, // display omitted
		{"type": "tool_use", "id": "t1", "name": "bash", "input": obj{"command": "ls && pwd"}, "caller": obj{"type": "direct"}},
		{"type": "tool_use", "id": "t2", "name": "bash", "input": obj{}},
	}
}

func wholeAnthropic(blocks []obj) string {
	raw, _ := json.Marshal(obj{"model": "m1-dated", "role": "assistant", "content": blocks, "stop_reason": "tool_use"})
	return string(raw)
}

// S55-4: every block goes back in order and unchanged, streamed or whole,
// also after the transcript was indented, saved and read again.
func TestThinkingReplay(t *testing.T) {
	t.Parallel()
	done := wholeAnthropic([]obj{{"type": "text", "text": "done"}})
	for name, first := range map[string]string{"stream": sse(anthropicStream(claudeBlocks()...)...), "whole": wholeAnthropic(claudeBlocks())} {
		t.Run(name, func(t *testing.T) {
			srv := newScripted(t, first, done, done)
			p := newAnthropicTest(t, srv.URL, ReplayThinking)
			msgs, resps := converse(t, p, 2, true)
			if resps[1].Message.Reasoning != nil {
				t.Fatal("kept reasoning for a reply without any")
			}
			var want any
			raw, _ := json.Marshal(claudeBlocks())
			_ = json.Unmarshal(raw, &want)
			got := srv.bodies[1]["messages"].([]any)[1].(map[string]any)["content"]
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("replayed %v\nwant %v", got, want)
			}

			saved, err := json.MarshalIndent(msgs[:4], "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			var loaded []Message
			if err := json.Unmarshal(saved, &loaded); err != nil {
				t.Fatal(err)
			}
			if _, err := p.Complete(context.Background(), Request{Messages: loaded, Tools: bashTool}); err != nil {
				t.Fatal(err)
			}
			if srv.raw[2] != srv.raw[1] {
				t.Fatalf("request changed after a reload:\n%s\n%s", srv.raw[1], srv.raw[2])
			}
			if a, b := msgs[1].Reasoning.Size(), loaded[1].Reasoning.Size(); a != b || a == 0 {
				t.Fatalf("size %d, reloaded %d", a, b)
			}
		})
	}
}

// S55-4: cache_control never lands on a thinking block.
func TestThinkingCacheControl(t *testing.T) {
	t.Parallel()
	mk := func(content string, blocks ...obj) Message {
		raw, _ := json.Marshal(blocks)
		return Message{Role: RoleAssistant, Content: content, Reasoning: &Reasoning{Native: raw, Provider: "claude-gw", Model: "m1"}}
	}
	thinking := obj{"type": "thinking", "thinking": "t", "signature": "s"}
	srv := newScripted(t, wholeAnthropic([]obj{{"type": "text", "text": "ok"}}))
	_, err := newAnthropicTest(t, srv.URL, ReplayThinking).Complete(context.Background(), Request{Messages: []Message{
		{Role: RoleUser, Content: "q"},
		mk("answer", obj{"type": "text", "text": "answer"}, thinking),
		mk("", thinking), // nothing here can carry a breakpoint
	}})
	if err != nil {
		t.Fatal(err)
	}
	var marked []string
	for _, m := range srv.bodies[0]["messages"].([]any) {
		for _, b := range m.(map[string]any)["content"].([]any) {
			if b := b.(map[string]any); b["cache_control"] != nil {
				marked = append(marked, fmt.Sprint(b["type"], " ", b["text"]))
			}
		}
	}
	if !reflect.DeepEqual(marked, []string{"text q", "text answer"}) {
		t.Fatalf("breakpoints on %v", marked)
	}
}

// S55-5: whole or nothing.
func TestThinkingNotReplayed(t *testing.T) {
	t.Parallel()
	native, _ := json.Marshal(claudeBlocks())
	base := func() Message {
		return Message{Role: RoleAssistant, Content: "Looking <now>.",
			ToolCalls: []ToolCall{{ID: "t1", Name: "bash", Arguments: `{ "command": "ls && pwd" }`}, {ID: "t2", Name: "bash", Arguments: ``}},
			Reasoning: &Reasoning{Native: native, Provider: "claude-gw", Model: "m1"}}
	}
	cases := []struct {
		name   string
		edit   func(*Message)
		model  string
		replay ReplayStyle
		want   bool
	}{
		{"unchanged", func(*Message) {}, "m1", ReplayThinking, true},
		{"setting off", func(*Message) {}, "m1", ReplayNone, false},
		{"other model", func(*Message) {}, "m2", ReplayThinking, false},
		{"other provider", func(m *Message) { m.Reasoning.Provider = "x" }, "m1", ReplayThinking, false},
		{"edited text", func(m *Message) { m.Content += "!" }, "m1", ReplayThinking, false},
		{"edited arguments", func(m *Message) { m.ToolCalls[0].Arguments = `{"command":"rm"}` }, "m1", ReplayThinking, false},
		{"dropped call", func(m *Message) { m.ToolCalls = m.ToolCalls[:1] }, "m1", ReplayThinking, false},
		{"changed id", func(m *Message) { m.ToolCalls[1].ID = "t9" }, "m1", ReplayThinking, false},
		{"not an array", func(m *Message) { m.Reasoning.Native = json.RawMessage(`null`) }, "m1", ReplayThinking, false},
		{"text reasoning", func(m *Message) { m.Reasoning = &Reasoning{Text: "t", Provider: "claude-gw", Model: "m1"} }, "m1", ReplayThinking, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := newScripted(t, wholeAnthropic([]obj{{"type": "text", "text": "ok"}}))
			m := base()
			c.edit(&m)
			_, err := newAnthropicTest(t, srv.URL, c.replay).Complete(context.Background(), Request{Model: c.model, Messages: []Message{{Role: RoleUser, Content: "q"}, m}})
			if err != nil {
				t.Fatal(err)
			}
			for _, word := range []string{"thinking", "c2lnMQ", "b3BhcXVl"} {
				if strings.Contains(srv.raw[0], word) != c.want {
					t.Fatalf("%q in the request: want %v\n%s", word, c.want, srv.raw[0])
				}
			}
		})
	}
}

// A server that signs nothing (llama.cpp) gets its thinking back as it sent
// it.
func TestUnsignedThinkingIsReplayed(t *testing.T) {
	t.Parallel()
	thinking := obj{"type": "thinking", "thinking": "hm", "signature": ""}
	srv := newScripted(t, wholeAnthropic([]obj{thinking, {"type": "text", "text": "hi"}}), wholeAnthropic([]obj{{"type": "text", "text": "ok"}}))
	converse(t, newAnthropicTest(t, srv.URL, ReplayThinking), 2, true)
	if !strings.Contains(srv.raw[1], `"thinking":"hm"`) || !strings.Contains(srv.raw[1], `"signature":""`) {
		t.Fatalf("not sent back: %s", srv.raw[1])
	}
}

// A reply that could not be sent back whole is not kept at all.
func TestThinkingNotKept(t *testing.T) {
	t.Parallel()
	text := obj{"type": "text", "text": "hi"}
	thinking := obj{"type": "thinking", "thinking": "t", "signature": "s"}
	citation := anthropicStream(thinking, text)
	citation = append(citation[:len(citation)-2:len(citation)-2],
		obj{"type": "content_block_delta", "index": 1, "delta": obj{"type": "citations_delta", "citation": obj{}}},
		obj{"type": "message_stop"})
	for name, reply := range map[string]string{
		"cut off before the signature": strings.Replace(wholeAnthropic([]obj{text, {"type": "thinking", "thinking": "t", "signature": ""}}), `"tool_use"`, `"max_tokens"`, 1),
		"empty text block":             sse(anthropicStream(thinking, obj{"type": "text", "text": ""}, text)...),
		"unknown delta":                sse(citation...),
	} {
		t.Run(name, func(t *testing.T) {
			_, resps := converse(t, newAnthropicTest(t, newScripted(t, reply).URL, ReplayThinking), 1, true)
			if m := resps[0].Message; m.Reasoning != nil || !strings.Contains(m.Content, "hi") {
				t.Fatalf("%+v", m)
			}
		})
	}
}
