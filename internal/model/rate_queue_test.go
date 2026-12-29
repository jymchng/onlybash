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

func askOnce(ctx context.Context, url, modelName string) error {
	resp, _, err := doWithRetry(ctx, modelName, http.DefaultClient, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodPost, url, http.NoBody)
	})
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// Forty agents at a provider that takes five requests in 100 ms: all are
// answered, and few requests are sent in vain. Each on its own, most were
// refused nine times and some gave up.
func TestRateLimitedRequestsComeBackInTurn(t *testing.T) {
	var mu sync.Mutex
	var taken []time.Time
	var refused atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		for len(taken) > 0 && now.Sub(taken[0]) > 100*time.Millisecond {
			taken = taken[1:]
		}
		if len(taken) >= 5 {
			refused.Add(1)
			w.Header().Set("Retry-After", fmt.Sprintf("%.3f", (100*time.Millisecond-now.Sub(taken[0])).Seconds()))
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		taken = append(taken, now)
	}))
	defer srv.Close()
	old := retryBase
	retryBase = time.Millisecond
	defer func() { retryBase = old }()
	var all sync.WaitGroup
	for i := range 40 {
		all.Go(func() {
			if err := askOnce(context.Background(), srv.URL, "m"); err != nil {
				t.Errorf("request %d: %v", i, err)
			}
		})
	}
	all.Wait()
	if n := refused.Load(); n > 100 {
		t.Errorf("%d requests were refused for 40", n)
	}
	rates.Lock()
	defer rates.Unlock()
	for key := range rates.queues {
		t.Errorf("a queue is left: %q", key)
	}
}

// Another model at the same address does not wait, and a request that is
// stopped leaves the queue to the others.
func TestRateLimitIsForOneModel(t *testing.T) {
	var limited atomic.Bool
	limited.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Model") == "" && limited.Load() {
			w.Header().Set("Retry-After", "0.3")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { first <- askOnce(ctx, srv.URL, "m") }()
	waits := func() bool {
		rates.Lock()
		defer rates.Unlock()
		for _, q := range rates.queues {
			return len(q.waiting) > 0
		}
		return false
	}
	for end := time.Now().Add(10 * time.Second); !waits(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("nothing waits")
		}
	}
	limited.Store(false)
	began := time.Now()
	if err := askOnce(context.Background(), srv.URL, "other"); err != nil || time.Since(began) > 250*time.Millisecond {
		t.Errorf("another model waited %s: %v", time.Since(began), err)
	}
	cancel()
	if err := <-first; err == nil {
		t.Error("the stopped request had an answer")
	}
	var told []RetryInfo
	if err := askOnce(WithRetryNotifier(context.Background(), func(i RetryInfo) { told = append(told, i) }), srv.URL, "m"); err != nil {
		t.Error(err)
	}
	if len(told) > 1 || len(told) == 1 && (told[0].Status != 429 || told[0].Attempt != 0) {
		t.Errorf("told %+v", told)
	}
}
