package model

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSessionHeadersPerHost(t *testing.T) {
	t.Parallel()
	ctx := WithSessionID(context.Background(), "ses_abc")
	for _, tc := range []struct {
		url        string
		claudeCode bool
	}{
		{"https://api.commandcode.ai/v1/messages", true},
		{"https://openrouter.ai/api/v1/chat/completions", true},
		{"https://api.anthropic.com/v1/messages", false},
		{"https://API.Anthropic.com./v1/messages", false},
	} {
		r, _ := http.NewRequestWithContext(ctx, http.MethodPost, tc.url, nil)
		setSessionHeaders(r)
		if got := r.Header.Get(HeaderSessionID); got != "ses_abc" {
			t.Errorf("%s: %s = %q", tc.url, HeaderSessionID, got)
		}
		if got := r.Header.Get(HeaderGenericSessionID); got != "ses_abc" {
			t.Errorf("%s: %s = %q", tc.url, HeaderGenericSessionID, got)
		}
		want := ""
		if tc.claudeCode {
			want = "ses_abc"
		}
		if got := r.Header.Get(HeaderClaudeCodeSessionID); got != want {
			t.Errorf("%s: %s = %q, want %q", tc.url, HeaderClaudeCodeSessionID, got, want)
		}
	}
	// No id on the context: no headers.
	r, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://example.com", nil)
	setSessionHeaders(r)
	if len(r.Header) != 0 {
		t.Errorf("headers without a session id: %v", r.Header)
	}
}

func TestWithSessionIDKeepsOuterID(t *testing.T) {
	t.Parallel()
	root := WithSessionID(context.Background(), "ses_root")
	child := WithSessionID(root, "ses_child") // a subagent's own session
	if got := SessionIDFrom(child); got != "ses_root" {
		t.Fatalf("child id = %q, want the root's", got)
	}
	if got := SessionIDFrom(WithSessionID(context.Background(), "  ")); got != "" {
		t.Fatalf("blank id stored: %q", got)
	}
}

// sessionHeaderServer records the session-id headers of the last request.
func sessionHeaderServer(t *testing.T, reply string) (*httptest.Server, *http.Header) {
	t.Helper()
	got := &http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = r.Header.Clone()
		_, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

func checkSessionHeaders(t *testing.T, h http.Header, id string) {
	t.Helper()
	for _, name := range []string{HeaderSessionID, HeaderClaudeCodeSessionID, HeaderGenericSessionID} {
		if got := h.Get(name); got != id {
			t.Errorf("%s = %q, want %q", name, got, id)
		}
	}
}

func TestSessionHeadersOnTheWire(t *testing.T) {
	t.Parallel()
	ctx := WithSessionID(context.Background(), "ses_wire")
	req := Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}

	t.Run("anthropic", func(t *testing.T) {
		t.Parallel()
		srv, got := sessionHeaderServer(t, `{"content":[{"type":"text","text":"ok"}],"usage":{}}`)
		p, _ := NewAnthropic(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "m"})
		if _, err := p.Complete(ctx, req); err != nil {
			t.Fatal(err)
		}
		checkSessionHeaders(t, *got, "ses_wire")
	})
	t.Run("openai", func(t *testing.T) {
		t.Parallel()
		srv, got := sessionHeaderServer(t, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{}}`)
		p, _ := NewOpenAI(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "m"})
		if _, err := p.Complete(ctx, req); err != nil {
			t.Fatal(err)
		}
		checkSessionHeaders(t, *got, "ses_wire")
	})
	t.Run("configured header wins", func(t *testing.T) {
		t.Parallel()
		srv, got := sessionHeaderServer(t, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{}}`)
		p, _ := NewOpenAI(ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "m",
			Headers: map[string]string{HeaderGenericSessionID: "mine"}})
		if _, err := p.Complete(ctx, req); err != nil {
			t.Fatal(err)
		}
		if v := got.Get(HeaderGenericSessionID); v != "mine" {
			t.Errorf("%s = %q, want the configured value", HeaderGenericSessionID, v)
		}
		if v := got.Get(HeaderSessionID); v != "ses_wire" {
			t.Errorf("%s = %q", HeaderSessionID, v)
		}
	})
}
