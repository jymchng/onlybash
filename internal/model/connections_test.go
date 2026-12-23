package model

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Many turns at once must not open a connection for each request: every one
// costs a TLS handshake at a real gateway. Counted, not timed: three waves of
// requests need the connections of one (card #291).
func TestManyRequestsShareConnections(t *testing.T) {
	const wave, waves = 60, 3
	answers := map[string]string{
		"openai":    "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
		"anthropic": anthropicOK,
		"codex":     "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n",
	}
	for name, answer := range answers {
		t.Run(name, func(t *testing.T) {
			var conns, waiting atomic.Int64
			var mu sync.Mutex
			all := make(chan struct{}) // closed when the whole wave is here
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				mu.Lock()
				here := all
				if waiting.Add(1)%wave == 0 {
					close(all)
					all = make(chan struct{})
				}
				mu.Unlock()
				<-here
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, answer)
				_ = http.NewResponseController(w).Flush() // the end of the body comes after the last event
				time.Sleep(time.Millisecond)
			}))
			srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
				if s == http.StateNew {
					conns.Add(1)
				}
			}
			srv.Start()
			t.Cleanup(srv.Close)
			p, err := NewFromConfig(ProviderConfig{Name: name, Wire: Wire(name), APIKey: "k", BaseURL: srv.URL, Model: "m",
				TokenSource: func(context.Context) (string, string, error) { return "k", "a", nil }})
			if err != nil {
				t.Fatal(err)
			}
			for range waves {
				var wg sync.WaitGroup
				for range wave {
					wg.Go(func() {
						resp, err := p.(StreamingProvider).CompleteStream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "hi"}}}, StreamHandler{Text: func(string) {}})
						if err != nil || resp.Message.Content != "hello" {
							t.Errorf("%v %v", resp, err)
						}
					})
				}
				wg.Wait()
				// A connection goes back to the pool just after its answer was
				// read.
				time.Sleep(20 * time.Millisecond)
			}
			if n := conns.Load(); n > wave+wave/10 {
				t.Errorf("%d requests, %d at a time, opened %d connections", wave*waves, wave, n)
			}
		})
	}
}

// Hundreds of turns refused together with the same Retry-After must not all
// come back in the same moment (card #291), and none before it.
func TestRetryAfterIsSpread(t *testing.T) {
	const turns, asked = 400, 2 * time.Second
	p := retryPolicy{attempts: 10, base: time.Second, cap: 32 * time.Second, maxWait: 5 * time.Minute}
	perTenth := map[time.Duration]int{}
	for range turns {
		d := p.delay(1, asked, p.maxWait)
		if d < asked {
			t.Fatalf("asked to wait %s, waits %s", asked, d)
		}
		if d > asked+p.base {
			t.Fatalf("asked to wait %s, waits %s: longer than needed", asked, d)
		}
		perTenth[d/(100*time.Millisecond)]++
	}
	if d := p.delay(1, p.maxWait, p.maxWait); d != p.maxWait {
		t.Errorf("a wait that just fits became %s", d)
	}
	for at, n := range perTenth {
		if n > turns/4 {
			t.Errorf("%d of %d turns come back in the same tenth of a second (%s)", n, turns, at*100*time.Millisecond)
		}
	}
}
