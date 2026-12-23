package api

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/steadytest"
)

// PRD-007: deliver 1,000 appended events to one SSE subscriber.
func BenchmarkStreamDelivery(b *testing.B) {
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		srv, mem := newTestAPI(b)
		id := fmt.Sprintf("tsk_bench_%d", i)
		_ = mem.CreateTask(context.Background(), &core.Task{ID: id, State: core.TaskRunning, Input: "x", CreatedAt: core.Now(), Version: 1})
		ts := httptest.NewServer(srv.Handler())
		resp, err := http.Get(ts.URL + "/v1/tasks/" + id + "/events/stream")
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		go func() {
			for j := 0; j < 1000; j++ {
				_ = mem.AppendEvent(context.Background(), &core.Event{ID: fmt.Sprintf("e%d", j), TaskID: id, Type: "model.delta", At: core.Now()})
			}
		}()
		sc := bufio.NewScanner(resp.Body)
		got := 0
		for got < 1000 && sc.Scan() {
			if strings.HasPrefix(sc.Text(), "data: ") {
				got++
			}
		}
		b.StopTimer()
		resp.Body.Close()
		ts.Close()
		if got != 1000 {
			b.Fatalf("delivered %d of 1000", got)
		}
	}
}

// BenchmarkStreamReconnect measures bytes and allocations for resuming at
// event 900 of 1,000 (PRD-028): a reconnect transfers only the tail.
func BenchmarkStreamReconnect(b *testing.B) {
	b.ReportAllocs()
	srv, mem := newTestAPI(b)
	ctx := context.Background()
	const id = "tsk_bench_resume"
	if err := mem.CreateTask(ctx, &core.Task{ID: id, State: core.TaskRunning, Input: "x", CreatedAt: core.Now(), Version: 1}); err != nil {
		b.Fatal(err)
	}
	for j := 0; j < 1000; j++ {
		if err := mem.AppendEvent(ctx, &core.Event{ID: fmt.Sprintf("e%d", j), TaskID: id, Type: "model.delta", Data: map[string]any{"text": "chunk"}, At: core.Now()}); err != nil {
			b.Fatal(err)
		}
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	var total int64
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp, err := http.Get(ts.URL + "/v1/tasks/" + id + "/events/stream?after_seq=900")
		if err != nil {
			b.Fatal(err)
		}
		cr := &countingReader{r: resp.Body}
		sc := bufio.NewScanner(cr)
		got := 0
		for got < 100 && sc.Scan() {
			if strings.HasPrefix(sc.Text(), "data: ") {
				got++
			}
		}
		resp.Body.Close()
		if got != 100 {
			b.Fatalf("delivered %d of the 100 resumed events", got)
		}
		total += cr.n
	}
	b.StopTimer()
	b.SetBytes(total / int64(b.N))
}

// TestPerformanceBudgetStreamLatency: an appended event reaches an SSE
// subscriber well within the old poll interval of 250 ms (PRD-002 push).
func TestPerformanceBudgetStreamLatency(t *testing.T) {
	if testing.Short() {
		t.Skip("performance budget")
	}
	srv, mem := newTestAPI(t)
	_ = mem.CreateTask(context.Background(), &core.Task{ID: "tsk_lat", State: core.TaskRunning, Input: "x", CreatedAt: core.Now(), Version: 1})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/v1/tasks/tsk_lat/events/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	n := 0
	deliver := func() {
		n++
		if err := mem.AppendEvent(context.Background(), &core.Event{ID: fmt.Sprintf("e%d", n), TaskID: "tsk_lat", Type: "note", At: core.Now()}); err != nil {
			t.Fatal(err)
		}
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "data: ") {
				return
			}
		}
		t.Fatalf("event %d not delivered: %v", n, sc.Err())
	}
	// A stream that polls has just looked when an event arrives, so each of
	// the following events would take it the whole interval.
	deliver()
	steadytest.Within(t, "an event", ssePollInterval/3, deliver)
}
