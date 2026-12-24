package model

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCodexNestedSSEUsageLimitDiagnostic(t *testing.T) {
	t.Parallel()
	const diagnostic = "You've hit your usage limit. Try again at 2026-12-21T00:00:00Z."
	for _, tc := range []struct {
		name  string
		event string
		data  string
	}{
		{
			name:  "nested error",
			event: "error",
			data:  `{"type":"error","error":{"type":"usage_limit_reached","message":"` + diagnostic + `"}}`,
		},
		{
			name:  "failed response",
			event: "response.failed",
			data:  `{"type":"response.failed","response":{"status":"failed","error":{"code":"usage_limit_reached","message":"` + diagnostic + `"}}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/responses" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "event: "+tc.event+"\ndata: "+tc.data+"\n\n")
			}))
			defer srv.Close()
			p, err := NewFromConfig(ProviderConfig{
				Name: "chatgpt", Wire: WireCodex, Model: "gpt-5", BaseURL: srv.URL,
				TokenSource: func(context.Context) (string, string, error) { return "token", "account", nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.Complete(context.Background(), Request{
				Messages: []Message{{Role: RoleUser, Content: "hi"}},
			})
			if err == nil {
				t.Fatal("expected usage-limit error")
			}
			for _, want := range []string{"usage_limit_reached", diagnostic} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("usage-limit diagnostic lost: error = %q; want substring %q", err.Error(), want)
				}
			}
		})
	}
}

func TestCodexHTTP429UsageLimitCurrentClassification(t *testing.T) {
	t.Parallel()
	err := codexHTTPError(http.StatusTooManyRequests, "gpt-5", []byte(
		`{"error":{"type":"usage_limit_reached","message":"You've hit your usage limit."}}`,
	))
	const want = "chatgpt: HTTP 429 usage_limit_reached: You've hit your usage limit."
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
	// The words only: Complete adds the rate-limit sentinel.
	if errors.Is(err, ErrRateLimited) || errors.Is(err, ErrTransient) {
		t.Fatalf("unexpected rate-limit or transient sentinel: %v", err)
	}
}

func TestCodexSSEErrorDiagnostics(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		data      string
		want      []string
		transient bool
	}{
		{
			name: "nested fields with outer message",
			data: `{"type":"error","message":"Request failed","error":{"type":"quota_error","code":"usage_limit_reached","message":"Try again tomorrow","resets_at":1797897600}}`,
			want: []string{"Request failed", "quota_error", "usage_limit_reached", "Try again tomorrow", "1797897600"},
		},
		{
			name: "unknown error",
			data: `{"type":"error","detail":"upstream refused the request"}`,
			want: []string{"upstream refused the request"},
		},
		{
			name: "top-level code",
			data: `{"type":"error","code":"usage_limit_reached","resets_at":1797897600}`,
			want: []string{"usage_limit_reached", "1797897600"},
		},
		{
			name: "top-level code with message",
			data: `{"type":"error","code":"usage_limit_reached","message":"You've hit your usage limit.","resets_at":1797897600}`,
			want: []string{"usage_limit_reached", "You've hit your usage limit.", "1797897600"},
		},
		{
			name: "null error with failed response",
			data: `{"type":"response.failed","error":null,"response":{"error":{"code":"usage_limit_reached","message":"Try again tomorrow"}}}`,
			want: []string{"usage_limit_reached", "Try again tomorrow"},
		},
		{
			name: "empty error",
			data: `{"type":"error"}`,
			want: []string{`{"type":"error"}`},
		},
		{
			name: "whitespace message",
			data: `{"type":"error","message":"  "}`,
			want: []string{`"type":"error"`},
		},
		{
			name:      "flat transient error",
			data:      `{"type":"error","message":"Connection reset by peer"}`,
			want:      []string{"Connection reset by peer"},
			transient: true,
		},
		{
			name:      "nested transient error",
			data:      `{"type":"error","error":{"code":"server_error","message":"Please retry"}}`,
			want:      []string{"server_error", "Please retry"},
			transient: true,
		},
		{
			name:      "failed response transient error",
			data:      `{"type":"response.failed","response":{"error":{"type":"internal_error","message":"Please retry"}}}`,
			want:      []string{"internal_error", "Please retry"},
			transient: true,
		},
		{
			name: "flat request error",
			data: `{"type":"error","message":"model not found"}`,
			want: []string{"model not found"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseCodexStream(strings.NewReader("data: "+tc.data+"\n\n"), "gpt-5", &streamState{})
			if err == nil {
				t.Fatal("expected SSE error")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q; want substring %q", err.Error(), want)
				}
			}
			if got := errors.Is(err, ErrTransient); got != tc.transient {
				t.Errorf("transient = %v, want %v: %v", got, tc.transient, err)
			}
			if got, want := errors.Is(err, ErrRateLimited), strings.Contains(tc.data, "usage_limit_reached"); got != want {
				t.Errorf("rate limited = %v, want %v: %v", got, want, err)
			}
		})
	}
}

// A used-up ChatGPT limit is a rate limit for the caller: a fallback model may
// answer.
func TestCodexUsageLimitIsARateLimit(t *testing.T) {
	t.Setenv("ONLYBASH_MAX_RETRIES", "0")
	const limit = `{"type":"error","error":{"type":"usage_limit_reached","message":"Try again tomorrow"}}`
	for _, status := range []int{http.StatusOK, http.StatusTooManyRequests} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			if status == http.StatusOK {
				_, _ = io.WriteString(w, "data: ")
			}
			_, _ = io.WriteString(w, limit+"\n\n")
		}))
		p, err := NewFromConfig(ProviderConfig{
			Name: "chatgpt", Wire: WireCodex, Model: "gpt-5", BaseURL: srv.URL,
			TokenSource: func(context.Context) (string, string, error) { return "token", "account", nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}); !errors.Is(err, ErrRateLimited) {
			t.Errorf("HTTP %d: %v", status, err)
		}
		srv.Close()
	}
}
