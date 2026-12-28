package model

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Card #459: a provider that sends nothing is reported, with the time that is
// left, until data comes.
func TestSilentProviderIsReported(t *testing.T) {
	oldAfter, oldIdle, oldAnswer := silenceAfter, streamIdleTimeout, answerTimeout
	silenceAfter, streamIdleTimeout, answerTimeout = 200*time.Millisecond, 1500*time.Millisecond, 1500*time.Millisecond
	t.Cleanup(func() { silenceAfter, streamIdleTimeout, answerTimeout = oldAfter, oldIdle, oldAnswer })
	fastStreamRetries(t)
	oldBase := retryBase
	retryBase = time.Millisecond
	t.Cleanup(func() { retryBase = oldBase })
	t.Setenv("ONLYBASH_MAX_RETRIES", "1")

	wait := func(r *http.Request, d time.Duration) {
		select {
		case <-r.Context().Done():
		case <-time.After(d):
		}
	}
	ping := func(w http.ResponseWriter, r *http.Request, line string) {
		for range 6 { // each longer than the notice takes, all together longer than the limit
			fmt.Fprint(w, line)
			w.(http.Flusher).Flush()
			wait(r, 300*time.Millisecond)
		}
	}
	const anthropicPing = "event: ping\ndata: {\"type\":\"ping\"}\n\n"
	whole := map[Wire]string{WireAnthropic: anthropicOK, WireOpenAI: openAIFinished, WireCodex: codexFinished}
	for _, wire := range []Wire{WireAnthropic, WireOpenAI, WireCodex} {
		for _, c := range []struct {
			name   string
			answer func(n int32, w http.ResponseWriter, r *http.Request) // before the whole answer
			fails  bool
			again  []bool // of each notice
		}{
			{"no silence", func(int32, http.ResponseWriter, *http.Request) {}, false, nil},
			{"slow to begin", func(_ int32, _ http.ResponseWriter, r *http.Request) { wait(r, 500*time.Millisecond) }, false, []bool{true}},
			{"headers, then nothing, once", func(n int32, w http.ResponseWriter, r *http.Request) {
				w.(http.Flusher).Flush()
				if n == 1 {
					wait(r, time.Minute)
				}
			}, false, []bool{true}},
			{"headers, then nothing, always", func(_ int32, w http.ResponseWriter, r *http.Request) {
				w.(http.Flusher).Flush()
				wait(r, time.Minute)
			}, true, []bool{true, false}},
		} {
			t.Run(string(wire)+", "+c.name, func(t *testing.T) {
				got, err := silenceOf(t, wire, func(n int32, w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					c.answer(n, w, r)
					fmt.Fprint(w, whole[wire])
				})
				if (err != nil) != c.fails {
					t.Fatalf("error %v", err)
				}
				if len(got) != 2*len(c.again) {
					t.Fatalf("want %d notices, each with its end: %+v", len(c.again), got)
				}
				for i, again := range c.again {
					on, off := got[2*i], got[2*i+1]
					if on.Over || on.Again != again || !on.Local || on.Silent < silenceAfter || on.Left <= 0 || on.Left > streamIdleTimeout-silenceAfter || !off.Over {
						t.Errorf("notice %d: %+v, then %+v", i, on, off)
					}
				}
			})
		}
	}
	// Signs of life start the time anew, and the notice stays until data comes.
	for wire, line := range map[Wire]string{WireAnthropic: anthropicPing, WireOpenAI: ": keep-alive\n\n"} {
		got, err := silenceOf(t, wire, func(_ int32, w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			ping(w, r, line)
			fmt.Fprint(w, whole[wire])
		})
		if err != nil || len(got) < 3 || !got[len(got)-1].Over {
			t.Fatalf("%s: %v, %+v", wire, err, got)
		}
		for _, i := range got[:len(got)-1] {
			if i.Over {
				t.Errorf("%s: the notice went for a sign of life: %+v", wire, got)
			}
		}
	}
}

func silenceOf(t *testing.T, wire Wire, answer func(n int32, w http.ResponseWriter, r *http.Request)) ([]SilenceInfo, error) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer(calls.Add(1), w, r)
	}))
	defer srv.Close()
	p, err := NewFromConfig(ProviderConfig{Name: "p", Wire: wire, APIKey: "k", Model: "m", BaseURL: srv.URL,
		TokenSource: func(context.Context) (string, string, error) { return "token", "account", nil }})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []SilenceInfo
	ctx := WithSilenceNotifier(context.Background(), func(i SilenceInfo) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, i)
	})
	_, err = p.(StreamingProvider).CompleteStream(ctx, Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, (&collected{}).handler())
	mu.Lock()
	defer mu.Unlock()
	return got, err
}
