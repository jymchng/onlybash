package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/auth"
)

const testKey = "sk-fake-0123456789"

func ask(cfg ProviderConfig) error {
	p, err := NewFromConfig(cfg)
	if err != nil {
		return err
	}
	_, err = p.Complete(context.Background(), Request{Model: "m1", MaxTokens: 5, Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	return err
}

// Every refusal says what is wrong and what gets further, on both APIs, and
// never shows the key (card #201).
func TestRefusalsSayWhatToDo(t *testing.T) {
	t.Setenv("ONLYBASH_MAX_RETRIES", "0")
	for _, c := range []struct {
		name   string
		status int
		body   string
		source string
		want   []string
		kind   error
	}{
		{"wrong stored key", 401, `{"error":{"type":"authentication_error","message":"bad key ` + testKey + `"}}`, "auth.json (onlybash auth login)",
			[]string{"acme refused the API key (HTTP 401).", "Store the right one: onlybash auth login acme · acme says", "acme says: bad key [API key]"}, ErrInvalidRequest},
		{"wrong key variable", 401, `{"error":"unauthorized"}`, "$ACME_API_KEY", []string{"Correct the variable ACME_API_KEY", "onlybash restart"}, ErrInvalidRequest},
		{"wrong key in settings", 401, `{}`, "settings providers.acme.apiKey", []string{"Correct providers.acme.apiKey in the settings file"}, ErrInvalidRequest},
		{"no credit", 402, `{"error":{"message":"Insufficient credits"}}`, "", []string{"no credit left", "(HTTP 402)", "Add credit", "/model"}, ErrInvalidRequest},
		{"no credit as 400", 400, `{"error":{"type":"invalid_request_error","message":"Your credit balance is too low"}}`, "", []string{"no credit left", "Add credit"}, ErrInvalidRequest},
		{"no quota", 429, `{"error":{"code":"insufficient_quota","message":"You exceeded your current quota"}}`, "", []string{"no credit left", "HTTP 429 insufficient_quota", "Add credit"}, ErrRateLimited},
		{"rate limit", 429, `{"error":{"message":"You exceeded your current quota per minute"}}`, "", []string{"accepts no more requests for now (HTTP 429)", "Wait", "per minute"}, ErrRateLimited},
		{"unknown model", 404, `{"error":{"type":"not_found_error","message":"model: m1"}}`, "", []string{`acme does not have the model "m1" (HTTP 404)`, "/model"}, ErrInvalidRequest},
		{"wrong address", 404, "404 page not found", "", []string{"API at http://127.0.0.1", "providers.acme.baseUrl URL"}, ErrInvalidRequest},
		{"forbidden", 403, `{"error":{"message":"no access"}}`, "", []string{"does not allow this", "acme says: no access"}, ErrInvalidRequest},
		{"error page", 503, "<html><head><title>503 Service\n Unavailable</title></head><body><h1>x</h1></body></html>", "", []string{"(HTTP 503)", "later", "acme says: 503 Service Unavailable"}, nil},
		{"sign-in page", 200, "<html><title>Hotel Wi-Fi</title></html>", "", []string{"answers, but not as an", "Hotel Wi-Fi"}, nil},
	} {
		for _, wire := range []Wire{WireOpenAI, WireAnthropic} {
			t.Run(c.name+"/"+string(wire), func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(c.status)
					_, _ = w.Write([]byte(c.body))
				}))
				defer srv.Close()
				err := ask(ProviderConfig{Name: "acme", Wire: wire, BaseURL: srv.URL, APIKey: testKey, KeySource: c.source})
				if err == nil {
					t.Fatal("no error")
				}
				for _, w := range c.want {
					if !strings.Contains(err.Error(), w) {
						t.Errorf("%q lacks %q", err, w)
					}
				}
				if strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "<h") {
					t.Errorf("shows the key or raw HTML: %q", err)
				}
				if c.kind != nil && !errors.Is(err, c.kind) {
					t.Errorf("%q is not %v", err, c.kind)
				}
			})
		}
	}
}

func TestNoKeySaysSo(t *testing.T) {
	err := statusProblem(ProviderConfig{Name: "acme", Wire: WireOpenAI}, "m", "http://x/v1", 401, []byte(`{}`))
	if !strings.HasPrefix(err.Error(), "acme got no API key (HTTP 401). Store one: onlybash auth login acme") {
		t.Fatal(err)
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

// A connection that fails says so without the request line.
func TestConnectionFailuresSayWhatToDo(t *testing.T) {
	t.Setenv("ONLYBASH_MAX_RETRIES", "0")
	for _, c := range []struct {
		name string
		err  error
		base string
		want []string
	}{
		{"refused here", &net.OpError{Op: "dial", Err: errors.New("connection refused")}, "http://localhost:11434/v1", []string{"Nothing answers at localhost:11434 (connection refused)", "Start the server"}},
		{"refused there", &net.OpError{Op: "dial", Err: errors.New("connection refused")}, "https://api.acme.test/v1", []string{"No connection to api.acme.test", "HTTPS_PROXY"}},
		{"no such name", &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "api.acme.test"}}, "https://api.acme.test/v1", []string{"address of api.acme.test cannot be found (no such host)", "Check the network"}},
		{"http only", errors.New("http: server gave HTTP response to HTTPS client"), "https://api.acme.test/v1", []string{"speaks http, not https", "baseUrl"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := ask(ProviderConfig{Name: "acme", Wire: WireOpenAI, BaseURL: c.base, APIKey: testKey, HTTPClient: &http.Client{Transport: failingTransport{c.err}}})
			if err == nil {
				t.Fatal("no error")
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%q lacks %q", err, w)
				}
			}
			if strings.Contains(err.Error(), "Post ") || strings.Contains(err.Error(), "dial tcp") {
				t.Errorf("shows the request: %q", err)
			}
		})
	}
}

// Neither an untrusted certificate nor an empty account gets better by
// sending again: both are said at once.
func TestNoRetryWhereItCannotHelp(t *testing.T) {
	oldBase := retryBase
	retryBase = time.Millisecond
	defer func() { retryBase = oldBase }()
	retried := func(srv *httptest.Server) (int, error) {
		n := 0
		p, _ := NewFromConfig(ProviderConfig{Name: "acme", Wire: WireOpenAI, BaseURL: srv.URL, APIKey: testKey})
		_, err := p.Complete(WithRetryNotifier(context.Background(), func(RetryInfo) { n++ }), Request{Model: "m1", Messages: []Message{{Role: RoleUser, Content: "hi"}}})
		return n, err
	}
	answer := func(status int, body string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		})
	}
	tls := httptest.NewTLSServer(answer(200, "{}"))
	defer tls.Close()
	if n, err := retried(tls); n != 0 || err == nil || !strings.Contains(err.Error(), "The certificate of 127.0.0.1") || !strings.Contains(err.Error(), "NODE_EXTRA_CA_CERTS") {
		t.Errorf("certificate: %d retries, %v", n, err)
	}
	empty := httptest.NewServer(answer(429, `{"error":{"code":"insufficient_quota","message":"x"}}`))
	defer empty.Close()
	if n, err := retried(empty); n != 0 || err == nil {
		t.Errorf("no quota: %d retries, %v", n, err)
	}
	busy := httptest.NewServer(answer(429, `{"error":{"message":"slow down"}}`))
	defer busy.Close()
	if n, _ := retried(busy); n == 0 {
		t.Error("a rate limit is not sent again")
	}
}

func TestListModelsUsesTheSameWords(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	cfg := ProviderConfig{Name: "acme", Wire: WireOpenAI, BaseURL: srv.URL, APIKey: testKey}
	_, listed := ListModels(context.Background(), cfg)
	asked := ask(cfg)
	if listed == nil || asked == nil || listed.Error() != asked.Error() {
		t.Fatalf("list %v\nturn %v", listed, asked)
	}
}

// The types of a StopFailure hook.
func TestFailureKind(t *testing.T) {
	cfg := ProviderConfig{Name: "acme", Wire: WireOpenAI}
	const none = `{"error":{"message":"The model x does not exist","code":"model_not_found"}}`
	for _, c := range []struct {
		status        int
		body          string
		kind, details string
	}{
		{429, `{}`, "rate_limit", "429 Too Many Requests"},
		{429, `{"error":{"message":"pay","code":"insufficient_quota"}}`, "billing_error", "429 Too Many Requests"},
		{402, `{}`, "billing_error", "402 Payment Required"},
		{401, `{}`, "authentication_failed", "401 Unauthorized"},
		{403, `{}`, "authentication_failed", "403 Forbidden"},
		{400, `{}`, "invalid_request", "400 Bad Request"},
		{400, `{"error":{"message":"maximum context length exceeded"}}`, "invalid_request", "400 Bad Request"},
		{404, none, "model_not_found", "404 Not Found"},
		{500, `{}`, "server_error", "500 Internal Server Error"},
		{529, `{}`, "server_error", "529"},
	} {
		for name, err := range map[string]error{"api": statusProblem(cfg, "x", "http://x/v1", c.status, []byte(c.body)), "chatgpt": codexHTTPError(c.status, "x", []byte(c.body))} {
			if kind, details := FailureKind(withGaveUp(fmt.Errorf("turn: %w", err), errors.New("gave up"))); kind != c.kind || details != c.details {
				t.Errorf("%s %d %s: %q %q, want %q %q", name, c.status, c.body, kind, details, c.kind, c.details)
			}
		}
	}
	for want, err := range map[string]error{
		"rate_limit":            fmt.Errorf("%w (%w)", codexHTTPError(429, "x", []byte(`{}`)), ErrRateLimited),
		"server_error":          fmt.Errorf("x: %w (%w)", ErrRateLimited, errDown), // overloaded
		"invalid_request":       fmt.Errorf("x: %w", ErrInvalidRequest),
		"authentication_failed": fmt.Errorf("chatgpt: %w", auth.ErrSignInAgain),
		"model_not_found":       fmt.Errorf("%w (%w)", codexHTTPError(400, "x", []byte(`{"error":{"code":"model_not_found"}}`)), ErrUnavailable),
		"unknown":               &Problem{What: "No connection", cause: errors.New("refused")},
	} {
		if kind, _ := FailureKind(err); kind != want {
			t.Errorf("%v: %q, want %q", err, kind, want)
		}
	}
}

// A model that is not available, and nothing else, lets a fallback answer.
func TestUnavailable(t *testing.T) {
	t.Setenv("ONLYBASH_MAX_RETRIES", "0")
	for status, want := range map[int]bool{400: false, 401: false, 403: false, 429: false, 500: true, 503: true, 529: true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":{"message":"no"}}`))
		}))
		cfg := ProviderConfig{APIKey: "k", BaseURL: srv.URL, Model: "m"}
		a, _ := NewAnthropic(cfg)
		o, _ := NewOpenAI(cfg)
		for _, p := range []Provider{a, o} {
			if _, err := p.Complete(context.Background(), Request{}); err == nil || errors.Is(err, ErrUnavailable) != want {
				t.Errorf("%s %d: %v", p.Name(), status, err)
			}
		}
		srv.Close()
	}
	if err := StillTooLong(errors.New("limit 5"), "Too long", "Do."); !errors.Is(err, ErrContextOverflow) || err.Error() != "Too long. Do. The provider says: limit 5" {
		t.Error(err)
	}
}

func TestImageRefused(t *testing.T) {
	for says, want := range map[string]bool{
		"messages.0.content.1.image.source.base64: image exceeds 5 MB maximum: 6000000 bytes > 5242880 bytes":                      true,
		"messages.2.content.0.image.source.base64.data: At least one of the image dimensions exceed max allowed size: 8000 pixels": true,
		"Image is too large":      true,
		"Could not process image": true,
		"The image data you provided does not represent a valid image. Please check your input and try again.": true,
		"this model does not support image input":                                                              false,
		"tools.0: image_url is not valid here, name is not valid":                                              false,
		"max_tokens: 9000 exceed the limit":                                                                    false,
	} {
		body, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]any{"type": "invalid_request_error", "message": says}})
		if err := statusProblem(ProviderConfig{Name: "anthropic"}, "m", "https://x/v1/messages", 400, body); ImageRefused(err) != want {
			t.Errorf("%q: %v", says, !want)
		}
	}
	if ImageRefused(nil) || ImageRefused(errors.New("the image is too large")) {
		t.Error("another error counts")
	}
}

// Failure also names a connection that failed, and only a failure that ends by
// itself is worth a wait.
func TestFailure(t *testing.T) {
	cfg := ProviderConfig{Name: "acme", Wire: WireOpenAI}
	for name, c := range map[string]struct {
		err    error
		want   string
		passes bool
	}{
		"no connection": {connectionProblem(cfg, &url.Error{Op: "Post", URL: "https://api.acme.test/v1", Err: errors.New("connection refused")}), ConnectionFailed, true},
		"sign-in page":  {notAPIProblem(cfg, "https://api.acme.test/v1", []byte("<html><title>Hotel</title>"), errors.New("invalid character")), ConnectionFailed, true},
		"down":          {statusProblem(cfg, "x", "http://x/v1", 529, []byte(`{}`)), "server_error", true},
		"limit":         {statusProblem(cfg, "x", "http://x/v1", 429, []byte(`{}`)), "rate_limit", true},
		"key":           {statusProblem(cfg, "x", "http://x/v1", 401, []byte(`{}`)), "authentication_failed", false},
		"another error": {errors.New("max turns reached"), "", false},
	} {
		if got := Failure(fmt.Errorf("turn: %w", c.err)); got != c.want || Passes(got) != c.passes {
			t.Errorf("%s: %q, passes %v", name, got, Passes(got))
		}
	}
}
