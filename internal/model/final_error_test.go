package model

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// An error's own code or HTTP status says whether the request is sent again;
// its text says so only when it has neither.
func TestFinalErrorIsReportedAtOnce(t *testing.T) {
	fastStreamRetries(t)
	t.Setenv("ONLYBASH_MAX_RETRIES", "1")
	for _, tc := range []struct {
		name   string
		wire   Wire
		status int
		body   string
		again  bool
		is     error
	}{
		{"bad request", WireCodex, 200, `{"type":"error","error":{"type":"invalid_request_error","code":null,"message":"The download of the file timed out."}}`, false, nil},
		{"bad request by its status", WireCodex, 200, `{"type":"error","status":400,"error":{"message":"stream error in input[3]"}}`, false, nil},
		{"bad request by a number", WireCodex, 200, `{"type":"error","code":400,"message":"internal error in the schema"}`, false, nil},
		{"login", WireCodex, 200, `{"type":"error","error":{"code":"token_expired","message":"The session timed out. Sign in again."}}`, false, nil},
		{"plan limit", WireCodex, 200, `{"type":"error","status":429,"error":{"type":"usage_limit_reached","message":"The models are overloaded; your limit resets tomorrow."}}`, false, ErrRateLimited},
		{"context too long", WireCodex, 200, `{"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"Your input exceeds the context window (internal error 7)."}}}`, false, nil},
		{"plan limit, HTTP 429", WireCodex, 429, `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","plan_type":"plus","resets_in_seconds":7200}}`, false, ErrRateLimited},
		{"bad request, HTTP 400", WireCodex, 400, `{"error":{"code":"invalid_value","message":"The download timed out."}}`, false, nil},

		{"time-out", WireCodex, 200, `{"type":"error","message":"The upstream request timed out"}`, true, ErrTransient},
		{"time-out with a code", WireCodex, 200, `{"type":"response.failed","response":{"status":"failed","error":{"code":"request_timeout","message":"The request timed out."}}}`, true, ErrTransient},
		{"time-out by its status", WireCodex, 200, `{"type":"error","status":504,"error":{"message":"No answer."}}`, true, ErrTransient},
		{"server error", WireCodex, 200, `{"type":"response.failed","response":{"status":"failed","error":{"code":"server_error","message":"An error occurred while processing your request."}}}`, true, ErrTransient},
		{"overloaded", WireCodex, 200, `{"type":"response.failed","response":{"status":"failed","error":{"code":"server_is_overloaded","message":"Try later."}}}`, true, ErrTransient},
		{"a code that says nothing", WireCodex, 200, `{"type":"error","error":{"type":"error","code":"unknown_error","message":"Connection reset by peer"}}`, true, ErrTransient},
		{"rate limit, HTTP 429", WireCodex, 429, `{"error":{"code":"rate_limit_exceeded","message":"Slow down."}}`, true, ErrRateLimited},

		{"chat API, bad request", WireOpenAI, 200, `{"error":{"type":"invalid_request_error","message":"The image download timed out."}}`, false, ErrInvalidRequest},
		{"chat API, bad request by a number", WireOpenAI, 200, `{"error":{"code":400,"message":"stream error: bad tool schema"}}`, false, ErrInvalidRequest},
		{"chat API, server error", WireOpenAI, 200, `{"error":{"type":"InternalServerError","code":"500","message":"Connection reset by peer"}}`, true, ErrTransient},
		{"chat API, no code", WireOpenAI, 200, `{"error":{"message":"The upstream request timed out"}}`, true, ErrTransient},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				if tc.status != http.StatusOK {
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.body)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: "+tc.body+"\n\n")
			}))
			defer srv.Close()
			p, err := NewFromConfig(ProviderConfig{
				Name: "p", Wire: tc.wire, Model: "m", BaseURL: srv.URL, APIKey: "k",
				TokenSource: func(context.Context) (string, string, error) { return "token", "account", nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.(StreamingProvider).CompleteStream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, StreamHandler{Text: func(string) {}})
			if err == nil || tc.is != nil && !errors.Is(err, tc.is) || !tc.again && errors.Is(err, ErrTransient) {
				t.Errorf("error = %v, want one that is %v", err, tc.is)
			}
			want := int32(1)
			if tc.again {
				want = 2
			}
			if got := calls.Load(); got != want {
				t.Errorf("%d requests, want %d: %v", got, want, err)
			}
		})
	}
}
