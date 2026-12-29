package model_test

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

var updateRequests = flag.Bool("update", false, "rewrite the golden request file")

// goldenTransport records request bodies and answers in the provider's
// dialect, with reasoning in the reply.
type goldenTransport struct {
	wire   string
	bodies [][]byte
}

func (g *goldenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	g.bodies = append(g.bodies, b)
	reply := `{"model":"m","choices":[{"message":{"role":"assistant","content":"ok","reasoning_content":"because"},"finish_reason":"stop"}]}`
	if g.wire == "anthropic" {
		reply = `{"model":"m","role":"assistant","content":[{"type":"thinking","thinking":"because","signature":"c2ln"},{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(reply)), Request: r}, nil
}

func goldenRequest(effort string) model.Request {
	return model.Request{
		Model:  "some-model",
		System: "You are <b>helpful</b> & terse.",
		Messages: []model.Message{
			{Role: model.RoleUser, Content: "list \"files\" <now> é 漢"},
			{Role: model.RoleAssistant, Content: "Looking.", ToolCalls: []model.ToolCall{
				{ID: "c1", Name: "bash", Arguments: `{"command": "ls && echo <x>"}`},
				{ID: "c2", Name: "bash", Arguments: `not json`},
			}},
			{Role: model.RoleTool, ToolCallID: "c1", Name: "bash", Content: "a\nb"},
			{Role: model.RoleTool, ToolCallID: "c2", Name: "bash", Content: "error"},
			{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c3", Name: "bash", Arguments: `{}`}}},
			{Role: model.RoleTool, ToolCallID: "c3", Name: "bash", Content: "done", Reminder: "<system-reminder>budget</system-reminder>"},
			{Role: model.RoleAssistant, Content: "All done."},
			{Role: model.RoleUser, Content: "thanks, go on"},
		},
		Tools: []model.ToolSchema{{Name: "bash", Description: "run <a> command", Parameters: map[string]any{
			"type": "object", "properties": map[string]any{"command": map[string]any{"type": "string"}},
		}}},
		MaxTokens:   1000,
		Temperature: 0.5,
		Stop:        []string{"END"},
		Cache:       model.PromptCache{Key: "ses_1", TTL: "1h"},
		Effort:      effort,
	}
}

// S55-7: every built-in provider without a reasoning setting sends exactly
// the bytes it sent before reasoning was kept. The golden file was written
// by the code before that change; do not regenerate it to make this pass.
func TestRequestsUnchangedWithoutReasoning(t *testing.T) {
	st := config.BuiltinSettings()
	var got bytes.Buffer
	for _, name := range st.ProviderNames() {
		ps := st.Providers[name]
		if ps.API == "responses" {
			ps.API = "openai" // as at a gateway
		}
		if name == "deepseek" || name == "mistral" || (ps.API != "openai" && ps.API != "anthropic") {
			continue
		}
		cfg, err := (&config.Config{}).ProviderConfigFor(name, "some-model")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Cloud != nil && ps.API == "anthropic" {
			continue // newer than the file, with tests of its own
		}
		cfg.Wire, cfg.Reasoning.Replay = model.Wire(ps.API), model.ReplayNone // as without the setting
		tr := &goldenTransport{wire: ps.API}
		cfg.HTTPClient, cfg.APIKey = &http.Client{Transport: tr}, "k"
		p, err := model.NewFromConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, effort := range []string{"", "max"} {
			for _, h := range []model.StreamHandler{{}, {Text: func(string) {}}} {
				req := goldenRequest(effort)
				// History kept while another setting was on is not sent.
				req.Messages[1].Reasoning = &model.Reasoning{Text: "because", Provider: name, Model: "some-model"}
				resp, err := p.(model.StreamingProvider).CompleteStream(context.Background(), req, h)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if resp.Message.Reasoning != nil || resp.ReasoningOff != 0 {
					t.Fatalf("%s: reasoning stored without the setting", name)
				}
			}
		}
		for i, b := range tr.bodies {
			if name == "gemini" { // newer than the file: TestGeminiSignatures
				b = []byte(strings.ReplaceAll(string(b), `,"extra_content":{"google":{"thought_signature":"skip_thought_signature_validator"}}`, ""))
			}
			// Newer than the file: what the documentation asks for (dialect).
			b = []byte(strings.ReplaceAll(string(b), `"max_tokens":1000,"temperature"`, `"max_completion_tokens":1000,"temperature"`))
			fmt.Fprintf(&got, "%s %d %s\n", name, i, b)
		}
	}
	path := filepath.Join("testdata", "requests.golden")
	if *updateRequests {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Newer than the file: a result's name goes only where it is a field, and
	// Mistral has ids of its own (TestEveryProviderCarriesATurn).
	named := regexp.MustCompile(`("tool_call_id":"[^"]*"),"name":"bash"`)
	plain := func(b []byte) []string {
		return slices.DeleteFunc(strings.Split(named.ReplaceAllString(string(b), "$1"), "\n"), func(l string) bool { return strings.HasPrefix(l, "mistral ") })
	}
	g, w := plain(got.Bytes()), plain(want)
	if len(g) != len(w) {
		t.Fatalf("%d requests, want %d", len(g), len(w))
	}
	for i := range w {
		if g[i] != w[i] {
			t.Errorf("request changed:\n got %s\nwant %s", g[i], w[i])
		}
	}
}
