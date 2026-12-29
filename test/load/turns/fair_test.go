//go:build load && linux

package turns

import (
	"flag"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	flagCrowd      = flag.Int("load.crowd", 0, "subagents of the one busy conversation in TestFair")
	flagCrowdEvery = flag.Duration("load.crowd.every", 10*time.Millisecond, "time between two pieces of a subagent's answer")
	flagSlower     = flag.Duration("load.crowd.max", 0, "fail when the crowd adds more than this to p95 of the other conversations' turns")
)

const (
	crowdPrompt = "bring-the-crowd"
	noisePrompt = "make-noise"
)

// noise is the answers of the subagents: they go on until stop closes.
type noise struct {
	subagents int
	every     time.Duration
	stop      chan struct{}
	now       atomic.Int64
}

// crowd answers for the busy conversation and its subagents.
func (m *standin) crowd(w http.ResponseWriter, r *http.Request, text, role string) bool {
	brings, noisy := strings.Contains(text, crowdPrompt), strings.Contains(text, noisePrompt)
	if role != "user" || !brings && !noisy {
		if strings.Contains(text, mark) {
			return false
		}
		brings, noisy = false, false
	}
	const frame = `data: {"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[{"index":0,"delta":%s,"finish_reason":%s}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}}` + "\n\n"
	w.Header().Set("Content-Type", "text/event-stream")
	finish := `"stop"`
	switch {
	case noisy:
		m.noise.now.Add(1)
		defer m.noise.now.Add(-1)
		tick := time.NewTicker(m.noise.every)
		defer tick.Stop()
		for more := true; more; {
			select {
			case <-tick.C:
				fmt.Fprintf(w, frame, `{"content":"noise "}`, "null")
				_ = http.NewResponseController(w).Flush()
			case <-m.noise.stop:
				more = false
			case <-r.Context().Done():
				more = false
			}
		}
	case brings:
		var calls []string
		for i := range m.noise.subagents {
			calls = append(calls, fmt.Sprintf(`{"index":%d,"id":"c%d","type":"function","function":{"name":"task","arguments":"{\"agent_id\":\"noise\",\"input\":\"%s %d\",\"description\":\"noise\"}"}}`, i, i, noisePrompt, i))
		}
		fmt.Fprintf(w, frame, `{"tool_calls":[`+strings.Join(calls, ",")+`]}`, "null")
		finish = `"tool_calls"`
	default:
		fmt.Fprintf(w, frame, `{"content":"they work"}`, "null")
	}
	fmt.Fprintf(w, frame, "{}", finish)
	fmt.Fprint(w, "data: [DONE]\n\n")
	return true
}

// TestFair compares the turns of a few conversations alone with the same
// beside one conversation whose many subagents write all the time.
func TestFair(t *testing.T) {
	if *flagCrowd == 0 {
		t.Skip("-load.crowd says how many subagents")
	}
	*flagWatch = true
	m := newStandin(t, false, *flagChunks, *flagEvery)
	m.noise = &noise{subagents: *flagCrowd, every: *flagCrowdEvery, stop: make(chan struct{})}
	stop := sync.OnceFunc(func() { close(m.noise.stop) })
	defer stop()
	d := startDaemon(t, m)
	var agent struct {
		ID string `json:"id"`
	}
	if err := d.call("POST", d.API+"/v1/agents", map[string]any{"name": "fair", "model": "standin-1", "execution": map[string]any{"permission_mode": "bypassPermissions"}}, &agent); err != nil {
		t.Fatal(err)
	}
	var sessions []*session
	for i := range 8 {
		sessions = append(sessions, &session{d: d, m: m, agent: agent.ID, name: fmt.Sprint("text-", i)})
	}
	round := func(what string) (whole []time.Duration) {
		var mu sync.Mutex
		var wg sync.WaitGroup
		var start, first []time.Duration
		d.sent = nil
		before, began := d.stats(false), time.Now()
		reads := d.readers(4)
		for _, s := range sessions {
			wg.Go(func() {
				for range *flagRounds {
					a, err := s.turn()
					if err != nil {
						t.Error(err)
						return
					}
					mu.Lock()
					start, first, whole = append(start, a.start), append(first, a.first), append(whole, a.whole)
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		after := d.stats(false)
		fmt.Printf("%s (%.0f%% of a CPU):\n  until the model is asked: %s\n  first text: %s\n  added to a turn: %s\n%s%s", what,
			(after.CPU-before.CPU)/time.Since(began).Seconds()*100, spread(start), spread(first), spread(whole), reads(), d.delivery())
		return whole
	}
	if _, err := sessions[0].turn(); err != nil { // what only the first turn does
		t.Fatal(err)
	}
	alone := round("alone")
	var ref struct {
		TaskID string `json:"task_id"`
	}
	if err := d.call("POST", d.API+"/v1/agents/"+agent.ID+"/tasks", map[string]any{"input": crowdPrompt}, &ref); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Minute); m.noise.now.Load() < int64(*flagCrowd); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d subagents work", m.noise.now.Load(), *flagCrowd)
		}
	}
	beside := round(fmt.Sprintf("beside %d subagents of one conversation", *flagCrowd))
	stop()
	if t.Failed() || len(alone) == 0 || len(beside) == 0 {
		return
	}
	p95 := func(v []time.Duration) time.Duration { return v[len(v)*95/100] } // sorted by spread
	if more := p95(beside) - p95(alone); *flagSlower > 0 && more > *flagSlower {
		t.Errorf("the crowd adds %s to p95 of a turn, more than %s", more, *flagSlower)
	}
}
