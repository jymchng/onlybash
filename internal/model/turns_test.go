package model_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

// Every built-in provider goes through the same turns, against a stand-in that
// answers as the provider's public documentation says (docs/providers.md has
// the pages and the days), and that refuses what it says is refused. Nothing
// reaches the network: the stand-in is the HTTP client.

// service is what a provider's documentation says about its API.
type service struct {
	at string // the address of a turn

	// thinks is where a reply's thinking comes: the field's name, "parts" of
	// the content, "items" of the Responses API, Gemini's "signature"; "" for
	// none that goes back.
	thinks string
	back   bool   // and it must come back with the calls, unchanged
	callID string // the id of a call begins so
	whole  bool   // a call comes in one piece, not with its arguments in several
	refuse func(body map[string]any) string

	refusal string // how a refusal ends; "" for none documented
	cut     string // how the output limit ends an answer, if not with "length"
	midway  string // an error in the middle of a stream, "" for none documented
	cached  string // where the cached tokens are, if not in the details
	limit   http.Header
}

var services = map[string]service{
	"openai": {at: "https://api.openai.com/v1/responses", thinks: "items", back: true, callID: "call_", refusal: "item"},
	"xai":    {at: "https://api.grok.com/v1/responses", thinks: "items", back: true, callID: "call_", refuse: asksForSealed},

	"gemini":   {at: "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", thinks: "signature", back: true, callID: "function-call-", whole: true},
	"mistral":  {at: "https://api.mistral.ai/v1/chat/completions", thinks: "parts", back: true, whole: true, refuse: refuses(true, false, true), cut: "model_length"},
	"deepseek": {at: "https://api.deepseek.com/chat/completions", thinks: "reasoning_content", back: true, callID: "call_00_", refuse: refuses(true, false, false), cached: "hit"},
	"groq":     {at: "https://api.groq.com/openai/v1/chat/completions", callID: "call_", whole: true, refuse: refuses(false, true, false)},
	"openrouter": {at: "https://openrouter.ai/api/v1/chat/completions", thinks: "reasoning_details", back: true, callID: "call_", refuse: refuses(false, true, false), refusal: "content_filter",
		midway: `{"id":"1","error":{"code":429,"message":"Rate limit exceeded"},"choices":[{"index":0,"delta":{"content":""},"finish_reason":"error"}]}`,
		limit:  http.Header{"X-Ratelimit-Reset": {"1000000000000"}}},
	"together":  {at: "https://api.together.ai/v1/chat/completions", thinks: "reasoning_content", back: true, callID: "call_", refuse: refuses(true, false, false), cached: "top"},
	"fireworks": {at: "https://api.fireworks.ai/inference/v1/chat/completions", thinks: "reasoning_content", back: true, callID: "call_"},
	"cerebras":  {at: "https://api.cerebras.ai/v1/chat/completions", thinks: "reasoning", back: true, whole: true, limit: http.Header{"X-Ratelimit-Reset-Tokens-Minute": {"0.01"}}},
	"moonshot":  {at: "https://api.moonshot.ai/v1/chat/completions", thinks: "reasoning_content", back: true, callID: "bash:", refuse: reasonsInAll, cached: "top"},
	"ollama":    {at: "http://localhost:11434/v1/chat/completions", callID: "call_", whole: true},
	"lmstudio":  {at: "http://localhost:1234/v1/chat/completions", refuse: refuses(true, false, false)},
	"vllm":      {at: "http://localhost:8000/v1/chat/completions", callID: "chatcmpl-tool-"},
	"llamacpp":  {at: "http://localhost:8080/v1/chat/completions"},

	"opencode":    {at: "https://opencode.ai/inference/openai/v1/chat/completions", callID: "call_"},
	"commandcode": {at: "https://api.commandcode.ai/provider/v1/chat/completions", callID: "call_"},
}

// Kimi refuses a message with calls that has no reasoning_content.
func reasonsInAll(body map[string]any) string {
	for i, v := range list(body["messages"]) {
		if m := v.(map[string]any); m["tool_calls"] != nil && m["reasoning_content"] == nil {
			return fmt.Sprint("thinking is enabled but reasoning_content is missing in assistant tool call message at index ", i)
		}
	}
	return ""
}

// xAI recommends asking for the encrypted reasoning by name.
func asksForSealed(body map[string]any) string {
	if fmt.Sprint(body["include"]) != "[reasoning.encrypted_content]" {
		return "include"
	}
	return ""
}

// standIn answers one conversation.
type standIn struct {
	t      *testing.T
	s      service
	stream bool
	asked  int
	scene  string
	bodies []map[string]any
}

type cutBody struct{ io.Reader }

func (b cutBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}
func (cutBody) Close() error { return nil }

func (p *standIn) RoundTrip(r *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		p.t.Error(err)
	}
	p.asked++
	p.bodies = append(p.bodies, body)
	answer := func(status int, h http.Header, kind, text string) *http.Response {
		if h == nil {
			h = http.Header{}
		}
		h.Set("Content-Type", kind)
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(text)), Request: r}
	}
	if at := r.URL.String(); at != p.s.at {
		p.t.Errorf("asked %s, want %s", at, p.s.at)
	}
	refuse := p.refuse
	why := refuse(body)
	if why == "" && p.s.refuse != nil {
		why = p.s.refuse(body)
	}
	if why != "" {
		p.t.Errorf("refused: %s\n%s", why, raw)
		return answer(400, nil, "application/json", `{"error":{"message":"`+why+`"}}`), nil
	}
	if p.scene == "limit" && p.asked == 1 {
		return answer(429, p.s.limit.Clone(), "application/json", `{"error":{"code":429,"message":"slow down","type":"rate_limit"}}`), nil
	}
	streams, _ := body["stream"].(bool)
	text := p.reply(body, streams)
	kind := "application/json"
	if streams {
		kind = "text/event-stream"
	}
	out := answer(200, nil, kind, text)
	if p.scene == "breaks" && p.asked == 1 && streams {
		out.Body = cutBody{strings.NewReader(text[:strings.LastIndex(text[:strings.Index(text, `"lo"`)], "\n\n")+2])}
	}
	return out, nil
}

// refuse is what every API refuses: a result without its call, a call without
// its result, arguments that are no object, and an image that is not in a list.
func (p *standIn) refuse(body map[string]any) string {
	open := map[string]bool{}
	thought := false
	for _, v := range list(body["input"]) {
		it := v.(map[string]any)
		switch it["type"] {
		case "reasoning":
			if thought = true; it["encrypted_content"] != "ENC" {
				return "Could not decrypt the provided encrypted_content."
			}
		case "function_call":
			id := it["call_id"].(string)
			if !json.Valid([]byte(it["arguments"].(string))) || !strings.HasPrefix(it["arguments"].(string), "{") {
				return "arguments"
			}
			if p.s.back && strings.HasPrefix(id, p.s.callID+"own") && !thought {
				return "the reasoning item of " + id + " is missing"
			}
			open[id] = true
		case "function_call_output":
			if id := it["call_id"].(string); !open[id] {
				return "no call " + id
			} else {
				delete(open, id)
			}
			thought = false
		}
	}
	if len(open) > 0 {
		return fmt.Sprint("no result for ", open)
	}
	if why := p.refuseChat(body); why != "" {
		return why
	}
	if body["input"] != nil {
		if body["store"] != false {
			return "store"
		}
		for _, v := range list(body["tools"]) {
			if s, ok := v.(map[string]any)["strict"].(bool); !ok || s {
				return "strict"
			}
		}
	}
	return ""
}

func list(v any) []any { l, _ := v.([]any); return l }

// reply is the answer to the scene, in the provider's form.
func (p *standIn) reply(body map[string]any, stream bool) string {
	last := ""
	in := append(list(body["input"]), list(body["messages"])...)
	if len(in) > 0 {
		it := in[len(in)-1].(map[string]any)
		if last, _ = it["role"].(string); it["type"] == "function_call_output" {
			last = "tool"
		}
	}
	scene := p.scene
	if (scene == "calls" || scene == "moved") && last == "tool" {
		scene = "text"
	}
	if body["messages"] != nil {
		return p.chat(scene, stream)
	}
	return p.items(scene)
}

// items is a stream of the Responses API.
func (p *standIn) items(scene string) string {
	var b strings.Builder
	event := func(v map[string]any) {
		raw, _ := json.Marshal(v)
		fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", v["type"], raw)
	}
	var out []any
	item := func(it map[string]any) {
		event(map[string]any{"type": "response.output_item.done", "output_index": len(out), "item": it})
		out = append(out, it)
	}
	status, details := "completed", any(nil)
	event(map[string]any{"type": "response.created", "response": map[string]any{"status": "in_progress"}})
	say := func(words ...string) {
		for _, w := range words {
			event(map[string]any{"type": "response.output_text.delta", "delta": w})
		}
		item(map[string]any{"type": "message", "id": "msg_1", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": strings.Join(words, ""), "annotations": []any{}}}})
	}
	switch scene {
	case "calls":
		item(map[string]any{"type": "reasoning", "id": "rs_1", "summary": []any{}, "encrypted_content": "ENC"})
		say("Two", " calls.")
		for i, args := range []string{`{"command":"ls"}`, ``} {
			item(map[string]any{"type": "function_call", "id": fmt.Sprint("fc_", i), "call_id": fmt.Sprint(p.s.callID, "own", i), "name": "bash", "arguments": args})
		}
	case "cut":
		say("Hel", "lo")
		status, details = "incomplete", map[string]any{"reason": "max_output_tokens"}
	case "refusal":
		event(map[string]any{"type": "response.refusal.delta", "delta": "I will not."})
		item(map[string]any{"type": "message", "id": "msg_1", "role": "assistant", "content": []any{map[string]any{"type": "refusal", "refusal": "I will not."}}})
	default:
		say("Hel", "lo")
	}
	event(map[string]any{"type": "response." + status, "response": map[string]any{"status": status, "incomplete_details": details, "output": out,
		"usage": map[string]any{"input_tokens": 100, "output_tokens": 20, "input_tokens_details": map[string]any{"cached_tokens": 60}}}})
	return b.String()
}

func TestEveryProviderCarriesATurn(t *testing.T) {
	defer model.FastRetries()()
	t.Setenv("HOME", t.TempDir())
	st := config.BuiltinSettings()
	for _, name := range st.ProviderNames() {
		s, ok := services[name]
		if !ok {
			continue
		}
		for _, streams := range []bool{true, false} {
			for _, scene := range []string{"text", "calls", "image", "cut", "refusal", "limit", "breaks", "midway", "moved"} {
				if scene == "refusal" && s.refusal == "" || scene == "midway" && s.midway == "" {
					continue
				}
				t.Run(fmt.Sprintf("%s/%s/%t", name, scene, streams), func(t *testing.T) { carry(t, name, s, scene, streams) })
			}
		}
	}
}

func carry(t *testing.T, name string, s service, scene string, streams bool) {
	at := &standIn{t: t, s: s, scene: scene, stream: streams}
	cfg, err := (&config.Config{}).ProviderConfigFor(name, "some-model")
	if err != nil {
		t.Fatal(err)
	}
	cfg.APIKey, cfg.HTTPClient = "sk-test", &http.Client{Transport: at}
	p, err := model.NewFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req := model.Request{Model: "some-model", System: "Be brief.", MaxTokens: 1000, Effort: "high", Tools: goldenRequest("").Tools,
		Messages: []model.Message{{Role: model.RoleUser, Content: "hello"}}}
	shown := ""
	turn := func() *model.Response {
		t.Helper()
		h := model.StreamHandler{}
		if streams {
			shown = ""
			h.Text, h.Restart = func(d string) { shown += d }, func() { shown = "" }
		}
		out, err := p.(model.StreamingProvider).CompleteStream(context.Background(), req, h)
		if err != nil {
			t.Fatal(err)
		}
		if streams && shown != out.Message.Content {
			t.Errorf("shown %q, kept %q", shown, out.Message.Content)
		}
		return out
	}
	results := func(m model.Message) []model.Message {
		out := []model.Message{keep(t, m)}
		for _, c := range m.ToolCalls {
			out = append(out, model.Message{Role: model.RoleTool, ToolCallID: c.ID, Name: c.Name, Content: "a result"})
		}
		return out
	}
	switch scene {
	case "text", "limit", "breaks", "midway":
		out := turn()
		if out.Message.Content != "Hello" || out.StopReason != "end_turn" {
			t.Errorf("%+v", out)
		}
		if u := out.Usage; u.InputTokens != 40 || u.CacheRead != 60 || u.OutputTokens != 20 {
			t.Errorf("usage %+v", u)
		}
	case "calls":
		out := turn()
		c := out.Message.ToolCalls
		if len(c) != 2 || c[0].ID == c[1].ID || c[0].Name != "bash" || c[1].Name != "bash" || c[0].Arguments != `{"command":"ls"}` || strings.Trim(c[1].Arguments, "{} ") != "" || out.StopReason != "tool_use" || out.Message.Content != "Two calls." {
			t.Fatalf("%+v", out)
		}
		req.Messages = append(req.Messages, results(out.Message)...)
		if out = turn(); out.Message.Content != "Hello" {
			t.Errorf("%+v", out)
		}
	case "image":
		req.Messages[0].Images = []model.Image{{MediaType: "image/png", Data: "aW1n"}}
		turn()
		if raw, _ := json.Marshal(at.bodies[0]); !strings.Contains(string(raw), "data:image/png;base64,aW1n") {
			t.Errorf("no image: %s", raw)
		}
	case "cut":
		if out := turn(); out.StopReason != model.StopMaxTokens || out.Message.Content != "Hello" {
			t.Errorf("%+v", out)
		}
	case "refusal":
		if out := turn(); model.CutShort(out.StopReason, false) == nil {
			t.Errorf("%+v", out)
		}
	case "moved":
		// Begun with other providers, moved here, on with calls, and back to the first.
		req.Messages = slices.Concat(foreign, req.Messages)
		at.scene = "calls"
		out := turn()
		req.Messages = append(req.Messages, results(out.Message)...)
		turn()
		at.scene = "text"
		req.Messages = append(req.Messages, model.Message{Role: model.RoleAssistant, Content: "Hello"}, model.Message{Role: model.RoleUser, Content: "go on"})
		turn()
	}
}

// foreign is a conversation that other providers began, with their ids,
// thinking and signatures.
var foreign = []model.Message{
	{Role: model.RoleUser, Content: "look"},
	{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "toolu_01A09q90qw90lq917835lq9", Name: "bash", Arguments: `{"command":"ls"}`}, {ID: "toolu_01A09q90qw90lq917835lq8", Name: "bash", Arguments: `not json`}},
		Reasoning: &model.Reasoning{Provider: "anthropic", Model: "m", Native: json.RawMessage(`[{"type":"thinking","thinking":"because","signature":"c2ln"},{"type":"tool_use","id":"toolu_01A09q90qw90lq917835lq9","name":"bash","input":{"command":"ls"}}]`)}},
	{Role: model.RoleTool, ToolCallID: "toolu_01A09q90qw90lq917835lq9", Name: "bash", Content: "a"},
	{Role: model.RoleTool, ToolCallID: "toolu_01A09q90qw90lq917835lq8", Name: "bash", Content: "b"},
	{Role: model.RoleAssistant, Content: "Once more.", ToolCalls: []model.ToolCall{{ID: "function-call-1234", Name: "bash", Arguments: `{}`, Extra: `{"google":{"thought_signature":"SIG"}}`}}},
	{Role: model.RoleTool, ToolCallID: "function-call-1234", Name: "bash", Content: "c"},
	{Role: model.RoleAssistant, Content: "It is a folder.", Reasoning: &model.Reasoning{Provider: "deepseek", Model: "m", Text: "because"}},
}

// keep is m as the conversation's file gives it back.
func keep(t *testing.T, m model.Message) (out model.Message) {
	t.Helper()
	raw, err := json.Marshal(m)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// An OpenAI-compatible server that refuses tools by way of Chat Completions
// and names the other API is asked there, once and for all.
func TestServerNamesTheResponsesAPI(t *testing.T) {
	var asked []string
	at := &standIn{t: t, s: service{at: "https://gw.example/v1/responses", callID: "call_"}, scene: "text"}
	cfg := model.ProviderConfig{Name: "gw", Wire: model.WireOpenAI, BaseURL: "https://gw.example/v1", ExactBaseURL: true, HTTPClient: &http.Client{Transport: trip(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/responses") {
			return at.RoundTrip(r)
		}
		return &http.Response{StatusCode: 400, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(
			`{"error":{"message":"Function tools with reasoning_effort are not supported for m in /v1/chat/completions. To use function tools, use /v1/responses or set reasoning_effort to 'none'.","type":"invalid_request_error"}}`))}, nil
	})}}
	p, _ := model.NewFromConfig(cfg)
	req := goldenRequest("high")
	for range 2 {
		out, err := p.(model.StreamingProvider).CompleteStream(context.Background(), req, model.StreamHandler{Text: func(string) {}})
		if err != nil || out.Message.Content != "Hello" || out.EffortRefused != nil {
			t.Fatalf("%+v %v", out, err)
		}
	}
	if want := "/v1/chat/completions /v1/responses /v1/responses"; strings.Join(asked, " ") != want {
		t.Errorf("asked %v", asked)
	}
	if e := at.bodies[0]["reasoning"]; fmt.Sprint(e) != "map[effort:high]" {
		t.Errorf("effort %v", e)
	}
}

type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
