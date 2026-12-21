package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// cacheStreamTransport answers a chat-completions streaming request without
// network access, records the request body and streams an SSE response whose
// final chunk carries usage.
type cacheStreamTransport struct {
	bodies []string
	sse    string
}

func (t *cacheStreamTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(req.Body)
	t.bodies = append(t.bodies, string(b))
	body := t.sse
	if body == "" {
		body = "data: {\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hi\"}}]}\n\n" +
			"data: {\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]," +
			"\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":20,\"prompt_tokens_details\":{\"cached_tokens\":900}}}\n\n" +
			"data: [DONE]\n\n"
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

func newOpenAIStreamProvider(t *testing.T, base string, pc CacheStyle, tr *cacheStreamTransport) *OpenAI {
	t.Helper()
	p, err := NewOpenAI(ProviderConfig{
		APIKey:      "test-key",
		BaseURL:     base,
		Model:       "m",
		PromptCache: pc,
		HTTPClient:  &http.Client{Transport: tr},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Streamed chat-completions turns must report every cache shape exactly as
// non-streaming turns do.
func TestOpenAIStreamUsageCacheShapes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name              string
		usage             string
		in, out, read, wr int64
	}{
		{"openai cached", `{"prompt_tokens":1000,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":900}}`, 100, 20, 900, 0},
		{"deepseek hit tokens", `{"prompt_tokens":1000,"completion_tokens":20,"prompt_cache_hit_tokens":800,"prompt_cache_miss_tokens":200}`, 200, 20, 800, 0},
		{"gateway read and write", `{"prompt_tokens":1000,"completion_tokens":20,"cache_read_input_tokens":700,"cache_creation_input_tokens":100}`, 300, 20, 700, 100},
		{"input tokens details", `{"prompt_tokens":500,"completion_tokens":10,"input_tokens_details":{"cached_tokens":400}}`, 100, 10, 400, 0},
		{"cache read detail", `{"prompt_tokens":500,"completion_tokens":10,"cache_read_input_tokens_detail":250}`, 250, 10, 250, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := &cacheStreamTransport{sse: "data: {\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"}}]}\n\n" +
				"data: {\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":" + tc.usage + "}\n\n" +
				"data: [DONE]\n\n"}
			p := newOpenAIStreamProvider(t, "https://api.openai.com/v1", CacheAuto, tr)
			var streamed strings.Builder
			resp, err := p.CompleteStream(context.Background(), Request{
				System: "s", Messages: conversation(), Cache: PromptCache{Key: "ses_1"},
			}, StreamHandler{Text: func(s string) { streamed.WriteString(s) }})
			if err != nil {
				t.Fatal(err)
			}
			if streamed.String() != "ok" || resp.Message.Content != "ok" {
				t.Fatalf("content: streamed %q response %q", streamed.String(), resp.Message.Content)
			}
			u := resp.Usage
			if u.InputTokens != tc.in || u.OutputTokens != tc.out || u.CacheRead != tc.read || u.CacheWrite != tc.wr {
				t.Errorf("usage = %+v, want in=%d out=%d read=%d write=%d", u, tc.in, tc.out, tc.read, tc.wr)
			}
		})
	}
}

// The streamed request carries the same cache hints as the non-streaming one
// and keeps stream/stream_options compatibility.
func TestOpenAIStreamRequestCacheCompatibility(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		base       string
		style      CacheStyle
		ttl        string
		disabled   bool
		wantKey    bool
		wantRet    bool
		wantBreaks bool
	}{
		{"openai default", "https://api.openai.com/v1", CacheAuto, "", false, true, false, false},
		{"openai 1h", "https://api.openai.com/v1", CacheAuto, "1h", false, true, true, false},
		{"openai 24h", "https://api.openai.com/v1", CacheAuto, "24h", false, true, true, false},
		{"azure 1h", "https://acct.openai.azure.com", CacheAuto, "1h", false, true, true, false},
		{"openai disabled", "https://api.openai.com/v1", CacheAuto, "24h", true, false, false, false},
		{"gateway breakpoints", "https://openrouter.ai/api/v1", CacheAuto, "1h", false, false, false, true},
		{"deepseek automatic", "https://api.deepseek.com/v1", CacheAuto, "1h", false, false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := &cacheStreamTransport{}
			p := newOpenAIStreamProvider(t, tc.base, tc.style, tr)
			resp, err := p.CompleteStream(context.Background(), Request{
				System: "sys", Messages: conversation(),
				Cache: PromptCache{Key: "ses_1", TTL: tc.ttl, Disabled: tc.disabled},
			}, StreamHandler{Text: func(string) {}})
			if err != nil {
				t.Fatal(err)
			}
			if len(tr.bodies) != 1 {
				t.Fatalf("requests = %d", len(tr.bodies))
			}
			var body map[string]any
			if err := json.Unmarshal([]byte(tr.bodies[0]), &body); err != nil {
				t.Fatal(err)
			}
			if body["stream"] != true {
				t.Errorf("stream = %v, want true", body["stream"])
			}
			opts, _ := body["stream_options"].(map[string]any)
			if opts["include_usage"] != true {
				t.Errorf("stream_options = %v, want include_usage", body["stream_options"])
			}
			raw := tr.bodies[0]
			if got := strings.Contains(raw, `"prompt_cache_key":"ses_1"`); got != tc.wantKey {
				t.Errorf("prompt_cache_key present = %v, want %v: %s", got, tc.wantKey, raw)
			}
			if got := strings.Contains(raw, `"prompt_cache_retention":"24h"`); got != tc.wantRet {
				t.Errorf("prompt_cache_retention present = %v, want %v: %s", got, tc.wantRet, raw)
			}
			if got := strings.Contains(raw, "cache_control"); got != tc.wantBreaks {
				t.Errorf("cache_control present = %v, want %v: %s", got, tc.wantBreaks, raw)
			}
			if resp.Usage.CacheRead != 900 {
				t.Errorf("streamed cache read = %d, want 900", resp.Usage.CacheRead)
			}
		})
	}
}
