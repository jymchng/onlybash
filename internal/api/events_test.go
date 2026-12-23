package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// TestStreamEventsPush verifies a subscriber receives an appended event
// while the stream is open. TestPerformanceBudgetStreamLatency measures
// how soon.
func TestStreamEventsPush(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "pusher")
	now := core.Now()
	if err := mem.CreateTask(context.Background(), &core.Task{
		ID: "tsk_push", AgentID: agent.ID, State: core.TaskRunning, Input: "x", CreatedAt: now, Version: 1,
	}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/v1/tasks/tsk_push/events/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("stream status %d", resp.StatusCode)
	}
	// Give the handler a moment to subscribe, then append.
	time.Sleep(30 * time.Millisecond)
	if err := mem.AppendEvent(context.Background(), &core.Event{ID: "e1", TaskID: "tsk_push", Type: "note", At: now}); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(resp.Body)
	got := make(chan string, 1)
	go func() {
		for sc.Scan() {
			line := sc.Text()
			if len(line) > 6 && line[:6] == "data: " {
				got <- line[6:]
				return
			}
		}
	}()
	select {
	case payload := <-got:
		var ev core.Event
		if err := json.Unmarshal([]byte(payload), &ev); err != nil || ev.Type != "note" {
			t.Fatalf("event payload %s: %v", payload, err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("appended event was not pushed")
	}
}

// countingStore wraps a Memory store, counts ListEvents calls and hides the
// EventNotifier so the legacy poll path can also be exercised.
type countingStore struct {
	*store.Memory
	listEvents atomic.Int64
}

func (c *countingStore) ListEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error) {
	c.listEvents.Add(1)
	return c.Memory.ListEvents(ctx, taskID, afterSeq, limit)
}

// notifyingStore exposes WaitEvents while counting ListEvents.
type notifyingStore struct {
	*countingStore
	waits atomic.Int64
}

func (n *notifyingStore) WaitEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error) {
	n.waits.Add(1)
	return n.Memory.WaitEvents(ctx, taskID, afterSeq, limit)
}

// TestStreamWaitsWithoutPolling verifies the notifier path does not call
// ListEvents between appends (no 250ms scan).
func TestStreamWaitsWithoutPolling(t *testing.T) {
	t.Parallel()
	mem := store.NewMemory()
	cs := &countingStore{Memory: mem}
	ns := &notifyingStore{countingStore: cs}
	srv := New(Deps{Store: ns})
	now := core.Now()
	if err := mem.CreateTask(context.Background(), &core.Task{ID: "tsk_wait", State: core.TaskRunning, Input: "x", CreatedAt: now, Version: 1}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/v1/tasks/tsk_wait/events/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	for ns.waits.Load() == 0 { // until then it still replays what is stored
		if ctx.Err() != nil {
			t.Fatal("the stream never waits")
		}
		time.Sleep(5 * time.Millisecond)
	}
	before := cs.listEvents.Load()
	time.Sleep(400 * time.Millisecond)
	if after := cs.listEvents.Load(); after != before {
		t.Fatalf("notifier stream polled ListEvents %d times while idle", after-before)
	}
	// Push an event and check it arrives.
	if err := mem.AppendEvent(context.Background(), &core.Event{ID: "e1", TaskID: "tsk_wait", Type: "note", At: now}); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(resp.Body)
	lineCh := make(chan string, 1)
	go func() {
		for sc.Scan() {
			if l := sc.Text(); len(l) > 6 && l[:6] == "data: " {
				lineCh <- l
				return
			}
		}
	}()
	select {
	case l := <-lineCh:
		if len(l) == 0 {
			t.Fatal("empty")
		}
	case <-ctx.Done():
		t.Fatal("no pushed event")
	}
}

// TestNotificationsStream verifies /v1/events/stream delivers notices for a
// submitted task and a session created on the API.
func TestNotificationsStream(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/v1/events/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	got := make(chan Notification, 4)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			line := sc.Text()
			if len(line) > 6 && line[:6] == "data: " {
				var n Notification
				if json.Unmarshal([]byte(line[6:]), &n) == nil {
					got <- n
				}
			}
		}
	}()
	time.Sleep(30 * time.Millisecond)
	agent := createTestAgent(t, srv.Handler(), "notify")
	rec := doReq(t, srv.Handler(), "POST", "/v1/agents/"+agent.ID+"/tasks", map[string]any{"input": "hello"}, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit %d %s", rec.Code, rec.Body.String())
	}
	select {
	case n := <-got:
		if n.Type != "task.changed" || n.TaskID == "" {
			t.Fatalf("unexpected notification %+v", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no task.changed notification")
	}
}

// Card #136: a client that connects while a command runs gets its newest
// output, and one that reconnects from a replaced event goes on after it; with
// a store that pushes and with one that is polled, as another server on
// PostgreSQL is. The next output still arrives.
func TestStreamCurrentOutput(t *testing.T) {
	t.Parallel()
	for name, wrap := range map[string]func(*countingStore) store.Store{
		"push": func(c *countingStore) store.Store { return &notifyingStore{countingStore: c} },
		"poll": func(c *countingStore) store.Store { return pollOnly{c} },
	} {
		mem := store.NewMemory()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := mem.CreateTask(ctx, &core.Task{ID: "tsk_o", State: core.TaskRunning, Input: "x", CreatedAt: core.Now(), Version: 1}); err != nil {
			t.Fatal(err)
		}
		add := func(kind, tail string) {
			if err := mem.AppendEvent(ctx, &core.Event{TaskID: "tsk_o", Type: kind, At: core.Now(), Data: map[string]any{"tool_call_id": "c1", "tail": tail}}); err != nil {
				t.Error(err)
			}
		}
		add("tool.start", "")
		add("tool.output", "one")
		add("tool.output", "two")
		add("tool.output", "three")
		ts := httptest.NewServer(New(Deps{Store: wrap(&countingStore{Memory: mem})}).Handler())
		defer ts.Close()
		var got [2]string
		for i, after := range []string{"", "?after_seq=2"} {
			req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/v1/tasks/tsk_o/events/stream"+after, nil)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			sc := bufio.NewScanner(resp.Body)
			for sc.Scan() {
				var ev core.Event
				if l, ok := strings.CutPrefix(sc.Text(), "data: "); !ok || json.Unmarshal([]byte(l), &ev) != nil {
					continue
				}
				tail, _ := ev.Data["tail"].(string)
				got[i] += fmt.Sprintf("%d:%s ", ev.Seq, tail)
				if tail == "three" {
					add("tool.output", "four")
				}
				if tail == "four" {
					break
				}
			}
			add("tool.output", "three") // for the second client to find
		}
		if got[0] != "1: 4:three 5:four " || !strings.HasPrefix(got[1], "6:three 7:four") {
			t.Errorf("%s: clients got %q", name, got)
		}
	}
}

// pollOnly hides the store's EventNotifier.
type pollOnly struct{ store.Store }
