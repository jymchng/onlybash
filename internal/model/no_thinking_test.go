package model

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Card #407: alt+t. The request says so only to a model that takes it.
func TestNoThinking(t *testing.T) {
	t.Parallel()
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}],"content":[{"type":"text","text":"ok"}]}`))
	}))
	defer srv.Close()
	must := func(p *Anthropic, err error) *Anthropic {
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	mustO := func(p *OpenAI, err error) *OpenAI {
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	off := map[string]any{"thinking": map[string]any{"type": "disabled"}}
	for _, c := range []struct {
		p interface {
			Complete(context.Context, Request) (*Response, error)
		}
		model      string
		off        bool
		wantEffort string
	}{
		{must(NewAnthropic(ProviderConfig{BaseURL: srv.URL, APIKey: "k"})), "claude-opus-5", true, `"effort":"high"`},
		{must(NewAnthropic(ProviderConfig{BaseURL: srv.URL, APIKey: "k"})), "claude-opus-5-5", false, `"effort":"max"`},
		{must(NewAnthropic(ProviderConfig{BaseURL: srv.URL, APIKey: "k"})), "claude-fable-5", false, `"effort":"max"`},
		{mustO(NewOpenAI(ProviderConfig{BaseURL: srv.URL, APIKey: "k", Reasoning: ReasoningConfig{Off: off}})), "m", true, ""},
		{mustO(NewOpenAI(ProviderConfig{BaseURL: srv.URL, APIKey: "k"})), "m", false, `"reasoning_effort":"high"`},
	} {
		if _, err := c.p.Complete(context.Background(), Request{Model: c.model, Messages: []Message{{Role: RoleUser, Content: "x"}}, Effort: "max", NoThinking: true}); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(body, `"disabled"`) != c.off || !strings.Contains(body, c.wantEffort) || c.wantEffort == "" && strings.Contains(body, "effort") {
			t.Errorf("%T %s: %s", c.p, c.model, body)
		}
	}
}
