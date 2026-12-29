package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// cappedProvider rejects max_tokens above its limit, as real APIs do.
type cappedProvider struct {
	limit int
	seen  []int
}

func (p *cappedProvider) Name() string { return "capped" }

func (p *cappedProvider) Complete(_ context.Context, req model.Request) (*model.Response, error) {
	p.seen = append(p.seen, req.MaxTokens)
	if req.MaxTokens > p.limit {
		return nil, fmt.Errorf("status 400: max_tokens: %d > %d, which is the maximum allowed number of output tokens", req.MaxTokens, p.limit)
	}
	return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: "ok"}}, nil
}

func TestCompleteCappedRetriesAtModelLimit(t *testing.T) {
	p := &cappedProvider{limit: 64000}
	cfg := &Config{Provider: p, Agent: &core.Agent{Model: "capped-test-model"}, MaxOutputTokens: 128000}
	req := model.Request{Model: "capped-test-model", MaxTokens: outputCap(cfg, 8192)}
	if _, err := completeCapped(context.Background(), p, &req, nil); err != nil {
		t.Fatal(err)
	}
	if len(p.seen) != 2 || p.seen[0] != 128000 || p.seen[1] != 64000 {
		t.Fatalf("requests: %v", p.seen)
	}
	// The limit is remembered: the next request starts there.
	if n := outputCap(cfg, 8192); n != 64000 {
		t.Fatalf("remembered cap: %d", n)
	}
}

func TestPromptCacheKeyIsSession(t *testing.T) {
	cfg := &Config{Session: &core.Session{ID: "ses_9"}, Task: &core.Task{ID: "tsk_1"}}
	if k := promptCache(cfg).Key; k != "ses_9" {
		t.Fatalf("key %q", k)
	}
}

// scriptedRefusals answers with one error after another, then with a reply.
type scriptedRefusals struct {
	says []string
	seen []int
}

func (p *scriptedRefusals) Name() string { return "scripted" }

func (p *scriptedRefusals) Complete(_ context.Context, req model.Request) (*model.Response, error) {
	p.seen = append(p.seen, req.MaxTokens)
	if n := len(p.seen); n <= len(p.says) {
		return nil, fmt.Errorf("%s", p.says[n-1])
	}
	return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: "ok"}}, nil
}

// Only the model's own limit counts for the next request, and only once the
// model has answered under it. The person is told of it (card #529).
func TestWhatARefusalTeaches(t *testing.T) {
	for i, c := range []struct {
		says []string
		seen string
		kept int
		told string
	}{
		{[]string{"max_tokens is too large: 128000. This model supports at most 16384 completion tokens"}, "[128000 16384]", 16384, "[output_limit 16384]"},
		{[]string{"input length and `max_tokens` exceed context limit: 100240 + 128000 > 200000"}, "[128000 99760]", 128000, "[]"},
		{[]string{"This request requires more credits, or fewer max_tokens. You requested up to 128000 tokens, but can only afford 5123."}, "[128000 5123]", 128000, "[credit_limit 5123]"},
		{[]string{"This request would exceed your organization's rate limit of 8,000 output tokens per minute."}, "[128000]", 128000, "[]"},
		{[]string{"max_tokens exceeds the maximum: 32000", "bad tool name"}, "[128000 32000]", 128000, "[]"},
	} {
		name := fmt.Sprintf("taught-%d", i)
		p := &scriptedRefusals{says: c.says}
		told := []string{}
		ctx := model.WithLessonTeller(context.Background(), func(l model.Lesson) { told = append(told, fmt.Sprintf("%s %d", l.Kind, l.Limit)) })
		req := model.Request{Model: name, MaxTokens: 128000}
		_, _ = completeCapped(ctx, p, &req, nil)
		if got := fmt.Sprint(p.seen); got != c.seen {
			t.Errorf("%s: requests %s, want %s", c.says[0], got, c.seen)
		}
		if n := OutputLimit(p, name, 128000); n != c.kept {
			t.Errorf("%s: the next asks for %d, want %d", c.says[0], n, c.kept)
		}
		if got := fmt.Sprint(told); got != c.told {
			t.Errorf("%s: told %s, want %s", c.says[0], got, c.told)
		}
	}
}

// Two gateways can serve a model of the same name with different limits, and
// the person knows them by the names in the settings.
func TestALimitIsOfOneGateway(t *testing.T) {
	refuses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			MaxTokens int `json:"max_tokens"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.MaxTokens > 16384 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"max_tokens: 128000 > 16384, which is the maximum allowed number of output tokens for shared"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)
	}))
	defer refuses.Close()
	gateway := func(name, url string) model.Provider {
		p, err := model.NewFromConfig(model.ProviderConfig{Name: name, Wire: model.WireAnthropic, BaseURL: url, Model: "shared", KeyOptional: true})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	small, large := gateway("small-gw", refuses.URL), gateway("large-gw", "https://large.example")
	told := ""
	ctx := model.WithLessonTeller(context.Background(), func(l model.Lesson) { told = l.Provider })
	req := model.Request{Model: "shared", MaxTokens: 128000, Messages: []model.Message{{Role: model.RoleUser, Content: "hi"}}}
	if _, err := completeCapped(ctx, small, &req, nil); err != nil {
		t.Fatal(err)
	}
	if a, b := OutputLimit(small, "shared", 128000), OutputLimit(large, "shared", 128000); a != 16384 || b != 128000 {
		t.Errorf("limits %d and %d, want 16384 and 128000", a, b)
	}
	if told != "small-gw" {
		t.Errorf("told of %q", told)
	}
}
