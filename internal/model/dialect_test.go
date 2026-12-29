package model

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type answers func(n int, r *http.Request) (status int, h http.Header, body string)

// asked sends one request to a stand-in and says how often it was asked.
func asked(t *testing.T, cfg ProviderConfig, streams bool, answer answers) (*Response, int, error) {
	t.Helper()
	defer FastRetries()()
	n := 0
	cfg.APIKey = "sk-test"
	cfg.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		n++
		status, h, body := answer(n, r)
		if h == nil {
			h = http.Header{}
		}
		if strings.HasPrefix(body, "data:") {
			h.Set("Content-Type", "text/event-stream")
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	p, err := NewFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h := StreamHandler{}
	if streams {
		h.Text = func(string) {}
	}
	out, err := p.(StreamingProvider).CompleteStream(context.Background(), Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}}}, h)
	return out, n, err
}

const fine = `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`

// What the providers' documentation says about errors, in the words and at
// the places it says them.
func TestDocumentedErrors(t *testing.T) {
	for _, c := range []struct {
		name, body string
		status     int
		streams    bool
		asked      int
		is         error
		says       string
	}{
		{"a number as the code, in an answer", `{"error":{"code":402,"message":"Insufficient credits"}}`, 200, false, 1, ErrInvalidRequest, "has no credit left"},
		{"on the choice", `{"choices":[{"message":{"content":""},"finish_reason":"error","error":{"code":400,"message":"Provider returned error"}}]}`, 200, false, 1, ErrInvalidRequest, "Provider returned error"},
		{"only a text", `{"error":"model is loading"}`, 200, false, 1, ErrInvalidRequest, "model is loading"},
		{"a rate limit in the stream", `data: {"error":{"code":429,"message":"Rate limit exceeded"},"choices":[{"index":0,"delta":{"content":""},"finish_reason":"error"}]}` + "\n\n", 200, true, 2, nil, ""},
		{"broken off, says the reason", `data: {"choices":[{"index":0,"delta":{"content":"par"},"finish_reason":"insufficient_system_resource"}]}` + "\n\ndata: [DONE]\n\n", 200, true, 2, nil, ""},
		{"a list of fields", `{"detail":[{"loc":["body","top_k"],"msg":"Input should be greater than 0","type":"greater_than"}]}`, 422, false, 1, ErrInvalidRequest, "Input should be greater than 0 ([body top_k])"},
		{"in a list", `[{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}]`, 400, false, 1, ErrInvalidRequest, "refused the API key"},
		{"a wrong key as a bad request", `{"code":"Client specified an invalid argument","error":"Incorrect API key provided: ab***yz."}`, 400, false, 1, ErrInvalidRequest, "refused the API key"},
		{"no tools at the server", `{"error":{"message":"\"auto\" tool choice requires --enable-auto-tool-choice and --tool-call-parser to be set","type":"BadRequestError","code":400}}`, 400, false, 1, ErrInvalidRequest, "Start the server with --enable-auto-tool-choice"},
		{"no tools with the model", `{"error":{"message":"registry.ollama.ai/library/m does not support tools","type":"invalid_request_error"}}`, 400, false, 1, ErrInvalidRequest, "takes no tools with this model"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, n, err := asked(t, ProviderConfig{Name: "gw", Wire: WireOpenAI, BaseURL: "https://gw.example/v1", ExactBaseURL: true}, c.streams, func(n int, _ *http.Request) (int, http.Header, string) {
				if n > 1 {
					return 200, nil, fine
				}
				return c.status, nil, c.body
			})
			if n != c.asked || !errors.Is(err, c.is) || c.is != nil && !strings.Contains(err.Error(), c.says) {
				t.Errorf("asked %d times: %v", n, err)
			}
		})
	}
}

func TestShouldRetryFalse(t *testing.T) {
	_, n, err := asked(t, ProviderConfig{Name: "openrouter", Wire: WireOpenAI, BaseURL: "https://openrouter.ai/api/v1", ExactBaseURL: true}, true, func(int, *http.Request) (int, http.Header, string) {
		return 503, http.Header{"X-Should-Retry": {"false"}}, `{"error":{"code":503,"message":"no provider"}}`
	})
	if n != 1 || !errors.Is(err, ErrUnavailable) {
		t.Errorf("asked %d times: %v", n, err)
	}
}

func TestRateLimitResetTimes(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	for v, want := range map[string]time.Duration{"1800000030000": 30 * time.Second, "1800000030": 30 * time.Second, "30": 0, "1799999999000": 0, "soon": 0} {
		if got := retryAfter(429, http.Header{"X-Ratelimit-Reset": {v}}, now); got != want {
			t.Errorf("%s: %v, want %v", v, got, want)
		}
	}
}

func TestCallIDs(t *testing.T) {
	d := ProviderConfig{BaseURL: "https://api.mistral.ai/v1"}.dialect()
	a, b := d.callID("toolu_1"), d.callID("toolu_2")
	if d.callID("aB3dE6gH9") != "aB3dE6gH9" || a == b || a != d.callID("toolu_1") || len(a) != 9 {
		t.Errorf("%q %q", a, b)
	}
	if got := (dialect{}).callID("toolu_1"); got != "toolu_1" {
		t.Errorf("%q", got)
	}
}
