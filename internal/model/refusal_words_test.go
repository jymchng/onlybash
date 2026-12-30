package model

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The wait that a refusal names only in its words.
func TestSaidWait(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]time.Duration{
		"Rate limit reached for gpt-4o in organization org-1 on tokens per min (TPM): Limit 30000, Used 29000, Requested 4000. Please try again in 6s. Visit https://platform.openai.com/account/rate-limits to learn more.": 6 * time.Second,
		"Rate limit reached for gpt-4o on requests per min (RPM): Limit 3, Used 3, Requested 1. Please try again in 20ms.":                                                                                                   20 * time.Millisecond,
		"Rate limit reached for model `llama-3.3-70b-versatile` on tokens per day (TPD): Limit 100000, Used 99336, Requested 1500. Please try again in 12m2.304s.":                                                           12*time.Minute + 2304*time.Millisecond,
		"Requests to the ChatCompletions_Create Operation have exceeded token rate limit of your current pricing tier. Please retry after 26 seconds.":                                                                       26 * time.Second,
		"You exceeded your current quota. Please retry in 35.5s.": 35500 * time.Millisecond,
		"Too many tokens, please wait before trying again.":       0,
		"Please try again in a few minutes":                       0,
		"Please try again later. Limit 30":                        0,
		"retry after 3 attempts":                                  0,
	} {
		if got := saidWait(text); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}

// Only the limit that is used up says how long to wait.
func TestResetOfTheUsedLimit(t *testing.T) {
	t.Parallel()
	h := http.Header{}
	h.Set("x-ratelimit-reset-requests", "8h0m0s")
	h.Set("x-ratelimit-remaining-requests", "912")
	h.Set("x-ratelimit-reset-tokens", "7s")
	h.Set("x-ratelimit-remaining-tokens", "0")
	if d := retryAfter(429, h, time.Now()); d != 7*time.Second {
		t.Errorf("wait %s, want 7s", d)
	}
	h.Set("x-ratelimit-remaining-tokens", "40") // which one it is cannot be seen
	if d := retryAfter(429, h, time.Now()); d != 8*time.Hour {
		t.Errorf("wait %s, want 8h", d)
	}
}

// More tokens than the rate allows in a minute: asked once, and the
// conversation is to be made shorter.
func TestRequestOverTheRate(t *testing.T) {
	t.Parallel()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"Request too large for gpt-4o in organization org-1 on tokens per min (TPM): Limit 30000, Requested 41000. The input or output tokens must be reduced in order to run successfully.","type":"tokens","code":"rate_limit_exceeded"}}`)
	}))
	defer srv.Close()
	p, err := NewOpenAI(ProviderConfig{Name: "over-rate", Model: "m", BaseURL: srv.URL, APIKey: "secret-key", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if calls != 1 || !IsContextOverflow(err) || errors.Is(err, ErrRateLimited) || !strings.Contains(err.Error(), "in a minute") {
		t.Errorf("%d requests, %v", calls, err)
	}
}

// ChatGPT's refusal of a model, and one of a field.
func TestCodexModelOrField(t *testing.T) {
	t.Parallel()
	for msg, lacks := range map[string]bool{
		"The 'gpt-5.1-codex' model is not supported when using Codex with a ChatGPT account.":                 true,
		"The model 'gpt-9' is not supported":                                                                  true,
		"Model not supported":                                                                                 true,
		"Unsupported parameter: 'top_p' is not supported with this model.":                                    false,
		"Encrypted content is not supported with this model.":                                                 false,
		"The requested model accepts this tool; the service tier 'flex' is not supported for your workspace.": false,
	} {
		raw, _ := json.Marshal(map[string]string{"detail": msg})
		if got := strings.Contains(codexHTTPError(400, "m", raw).Error(), "is not available on this ChatGPT plan"); got != lacks {
			t.Errorf("%q: the model is missing: %v, want %v", msg, got, lacks)
		}
	}
}
