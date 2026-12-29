//go:build load && linux

package turns

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// spread says how the times lie, in milliseconds.
func spread(v []time.Duration) string {
	if len(v) == 0 {
		return "none"
	}
	slices.Sort(v)
	ms := func(q int) float64 { return float64(v[min(len(v)-1, len(v)*q/100)].Microseconds()) / 1000 }
	return fmt.Sprintf("%d, p50 / p95 / p99 / max %.1f / %.1f / %.1f / %.1f ms", len(v), ms(50), ms(95), ms(99), float64(v[len(v)-1].Microseconds())/1000)
}

// delivered notes how old an event is when a watching client has it. The
// event has the time at which the turn made it, just before it is stored.
func (d *daemon) delivered(line []byte) {
	data, ok := bytes.CutPrefix(line, []byte("data: "))
	if !ok {
		return
	}
	now := time.Now()
	var ev struct {
		At time.Time `json:"at"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.At.IsZero() {
		return
	}
	d.mu.Lock()
	d.sent = append(d.sent, now.Sub(ev.At))
	d.mu.Unlock()
}

func (d *daemon) delivery() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.sent) == 0 {
		return ""
	}
	return "  events at watching clients: " + spread(d.sent) + "\n"
}

// readers starts n clients that ask for a session, a page of sessions and the
// end of a turn's events, one request after the other. The result stops them
// and says what they got.
func (d *daemon) readers(n int) func() string {
	if n == 0 {
		return func() string { return "" }
	}
	var stop atomic.Bool
	var wg sync.WaitGroup
	var mu sync.Mutex
	var took []time.Duration
	failed := 0
	var page struct {
		Tasks []struct {
			ID string `json:"task_id"`
		} `json:"tasks"`
	}
	if err := d.call("GET", d.API+"/v1/tasks?limit=1", nil, &page); err != nil || len(page.Tasks) == 0 || page.Tasks[0].ID == "" {
		d.t.Fatalf("no task to read: %v", err)
	}
	task := d.API + "/v1/tasks/" + page.Tasks[0].ID
	urls := []string{task, task + "/events?after_seq=20", d.API + "/v1/sessions?limit=20&order=desc", d.API + "/healthz"}
	started := time.Now()
	for i := range n {
		wg.Go(func() {
			var own []time.Duration
			bad := 0
			for k := i; !stop.Load(); k++ {
				at := time.Now()
				if err := d.call("GET", urls[k%len(urls)], nil, nil); err != nil {
					bad++
					time.Sleep(10 * time.Millisecond)
					continue
				}
				own = append(own, time.Since(at))
			}
			mu.Lock()
			took, failed = append(took, own...), failed+bad
			mu.Unlock()
		})
	}
	return func() string {
		stop.Store(true)
		wg.Wait()
		return fmt.Sprintf("  API beside the turns, %d clients: %.0f requests a second, %d failed, %s\n", n, float64(len(took))/time.Since(started).Seconds(), failed, spread(took))
	}
}
