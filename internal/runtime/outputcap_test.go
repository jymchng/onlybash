package runtime

import (
	"context"
	"fmt"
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
