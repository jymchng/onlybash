package model

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Card #464: a provider that is silent is asked once more, whether nothing
// came at all, only headers, or a part of the answer; and not again when
// another model can take over. Another failure has its ten tries as before.
func TestSilentProviderIsAskedOnceMore(t *testing.T) {
	old, oldAnswer, oldBase := streamIdleTimeout, answerTimeout, retryBase
	streamIdleTimeout, answerTimeout, retryBase = 300*time.Millisecond, 300*time.Millisecond, time.Millisecond
	t.Cleanup(func() { streamIdleTimeout, answerTimeout, retryBase = old, oldAnswer, oldBase })
	fastStreamRetries(t)
	text := map[Wire]string{WireAnthropic: anthropicText, WireOpenAI: openAIText, WireCodex: codexText}
	whole := map[Wire]string{WireAnthropic: anthropicOK, WireOpenAI: openAIFinished, WireCodex: codexFinished}
	for _, wire := range []Wire{WireAnthropic, WireOpenAI, WireCodex} {
		for _, c := range []struct {
			name     string
			ways     []string // of each request; the last one of those that follow, too
			fallback bool
			asked    int32
			fails    string
		}{
			{"nothing at all", []string{"nothing"}, false, 2, ", twice."},
			{"headers only", []string{"headers"}, false, 2, ", twice."},
			{"a part of the answer", []string{"part"}, false, 2, ", twice."},
			{"nothing, then headers only", []string{"nothing", "headers"}, false, 2, ", twice."},
			{"nothing, once", []string{"nothing", "whole"}, false, 2, ""},
			{"a part, once", []string{"part", "whole"}, false, 2, ""},
			{"refused between", []string{"nothing", "503", "503", "503", "headers"}, false, 5, ", twice."},
			{"nothing at all, with a fallback model", []string{"nothing"}, true, 1, "for 300ms."},
			{"a part, with a fallback model", []string{"part"}, true, 1, "for 300ms."},
		} {
			t.Run(string(wire)+", "+c.name, func(t *testing.T) {
				t.Parallel()
				var calls atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body) // else a client that leaves is not noticed
					way := c.ways[min(int(calls.Add(1)), len(c.ways))-1]
					if way == "503" {
						w.WriteHeader(503)
						return
					}
					if way != "nothing" {
						w.Header().Set("Content-Type", "text/event-stream")
						if way == "part" {
							fmt.Fprint(w, text[wire])
						}
						if way == "whole" {
							fmt.Fprint(w, whole[wire])
							return
						}
						w.(http.Flusher).Flush()
					}
					select {
					case <-r.Context().Done():
					case <-time.After(10 * time.Second):
					}
				}))
				defer srv.Close()
				p, err := NewFromConfig(ProviderConfig{Name: "p", Wire: wire, APIKey: "k", Model: "m", BaseURL: srv.URL,
					HTTPClient:  &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: answerTimeout}},
					TokenSource: func(context.Context) (string, string, error) { return "token", "account", nil }})
				if err != nil {
					t.Fatal(err)
				}
				var waits []RetryInfo
				ctx := WithRetryNotifier(context.Background(), func(i RetryInfo) { waits = append(waits, i) })
				_, err = p.(StreamingProvider).CompleteStream(ctx, Request{HasFallback: c.fallback, Messages: []Message{{Role: RoleUser, Content: "hi"}}}, (&collected{}).handler())
				if calls.Load() != c.asked {
					t.Errorf("asked %d times, want %d (%v)", calls.Load(), c.asked, err)
				}
				if c.fails == "" {
					if err != nil {
						t.Fatal(err)
					}
					if len(waits) != 1 || waits[0].MaxAttempts != 2 || (c.ways[0] == "nothing") != (waits[0].Waited > 0) || !strings.Contains(waits[0].Reason, "sent nothing for 300ms") {
						t.Errorf("waits %+v", waits)
					}
					return
				}
				problem := (*Problem)(nil)
				if err == nil || !errors.As(err, &problem) || !errors.Is(err, ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "The provider sent nothing for 300ms") || !strings.Contains(err.Error(), c.fails) {
					t.Errorf("error %v", err)
				}
			})
		}
	}
}

func TestSilentErrorSaysMinutes(t *testing.T) {
	if got := (&silentError{waited: 5 * time.Minute, times: 2}).Error(); got != "the provider sent nothing for 5m, twice" {
		t.Fatal(got)
	}
}
