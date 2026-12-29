package model

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Anthropic takes twice the input price for tokens that it keeps for an hour,
// and says how many they are. A gateway may only say how many were written:
// then all are what the request asked for.
func TestCacheWritesOfAnHour(t *testing.T) {
	t.Parallel()
	price := Pricing{InputPerMTok: 3, OutputPerMTok: 15, CacheReadPerMTok: 0.3, CacheWritePerMTok: 3.75, Known: true}
	stream := func(usage string) string {
		return `data: {"type":"message_start","message":{"id":"m","role":"assistant","usage":` + usage + `}}` + "\n\n" +
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":0}}` + "\n\n" + `data: {"type":"message_stop"}` + "\n\n"
	}
	chunk := func(usage string) string {
		return `data: {"choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":` + usage + `}` + "\n\ndata: [DONE]\n\n"
	}
	whole := func(usage string) string {
		return `{"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":` + usage + `}`
	}
	for _, c := range []struct {
		name, api, ttl, answer string
		hour                   int64
		usd                    float64 // for a million tokens written
	}{
		{"an hour", "anthropic", "1h", stream(`{"cache_creation_input_tokens":1000000,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":1000000}}`), 1e6, 6},
		{"some of each", "anthropic", "1h", stream(`{"cache_creation_input_tokens":1000000,"cache_creation":{"ephemeral_5m_input_tokens":600000,"ephemeral_1h_input_tokens":400000}}`), 4e5, 4.65},
		{"refused by the provider", "anthropic", "1h", stream(`{"cache_creation_input_tokens":1000000,"cache_creation":{"ephemeral_5m_input_tokens":1000000}}`), 0, 3.75},
		{"no word of it", "anthropic", "1h", stream(`{"cache_creation_input_tokens":1000000}`), 1e6, 6},
		{"five minutes", "anthropic", "5m", stream(`{"cache_creation_input_tokens":1000000}`), 0, 3.75},
		{"a gateway", "openai", "1h", chunk(`{"prompt_tokens":1000000,"cache_creation_input_tokens":1000000}`), 1e6, 6},
		{"a gateway without a stream", "openai", "1h", whole(`{"prompt_tokens":1000000,"prompt_tokens_details":{"cache_write_tokens":1000000}}`), 1e6, 6},
		{"a gateway that says it", "openai", "1h", chunk(`{"prompt_tokens":1000000,"cache_creation_input_tokens":1000000,"prompt_tokens_details":{"cache_creation_token_details":{"ephemeral_1h_input_tokens":400000}}}`), 4e5, 4.65},
		{"a gateway, five minutes", "openai", "", chunk(`{"prompt_tokens":1000000,"cache_creation_input_tokens":1000000}`), 0, 3.75},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c.answer[0] != '{' {
				w.Header().Set("Content-Type", "text/event-stream")
			}
			_, _ = io.WriteString(w, c.answer)
		}))
		cfg := ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "m", PromptCache: CacheControl}
		var p StreamingProvider
		if c.api == "openai" {
			p, _ = NewOpenAI(cfg)
		} else {
			p, _ = NewAnthropic(cfg)
		}
		resp, err := p.CompleteStream(context.Background(), Request{Messages: conversation(), Cache: PromptCache{TTL: c.ttl}}, StreamHandler{Text: func(string) {}})
		srv.Close()
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if u := resp.Usage; u.CacheWrite != 1e6 || u.CacheWriteHour != c.hour || math.Abs(UsageCost(u, price)-c.usd) > 1e-9 {
			t.Errorf("%s: %+v costs $%v, want %d for an hour and $%v", c.name, u, UsageCost(u, price), c.hour, c.usd)
		}
	}
	// What a person set for them, and a model that costs nothing.
	if r := (Pricing{InputPerMTok: 3, CacheWritePerMTok: 7}).CacheWriteHourRate(); r != 7 {
		t.Errorf("rate %v", r)
	}
	if r := (Pricing{Known: true}).CacheWriteHourRate(); r != 0 {
		t.Errorf("rate %v of a free model", r)
	}
}
