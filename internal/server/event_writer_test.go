package server

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// countingBatchStore counts AppendEvents calls.
type countingBatchStore struct {
	*store.Memory
	mu     sync.Mutex
	calls  int
	events int
}

func (c *countingBatchStore) AppendEvents(ctx context.Context, events []*core.Event) error {
	c.mu.Lock()
	c.calls++
	c.events += len(events)
	c.mu.Unlock()
	return c.Memory.AppendEvents(ctx, events)
}

func (c *countingBatchStore) counts() (calls, events int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls, c.events
}

// S30-1: 1,000 stream frames reach the store in at most 20 AppendEvents calls.
func TestEventWriterBatchesStreamFrames(t *testing.T) {
	m := store.NewMemory()
	cs := &countingBatchStore{Memory: m}
	w := newEventWriter(func() store.Store { return cs }, eventWriterOptions{tick: time.Hour})

	const frames = 1000
	for i := 0; i < frames; i++ {
		w.Record(context.Background(), &core.Event{TaskID: "tsk_batch", Type: "model.delta", Data: map[string]any{"text": "x"}}, nil)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	calls, written := cs.counts()
	if calls > 20 {
		t.Fatalf("%d AppendEvents calls for %d frames, want <= 20", calls, frames)
	}
	if written != frames {
		t.Fatalf("written = %d, want %d", written, frames)
	}
	if evs, _ := m.ListEvents(context.Background(), "tsk_batch", 0, 0); len(evs) != frames {
		t.Fatalf("stored = %d, want %d", len(evs), frames)
	}
}

// S30-2: order is preserved per task and sequences are contiguous from a
// cursor, also when several tasks and small batches interleave.
func TestEventWriterKeepsTaskOrderAndSequences(t *testing.T) {
	m := store.NewMemory()
	w := newEventWriter(func() store.Store { return m }, eventWriterOptions{tick: time.Hour, batch: 7})
	ctx := context.Background()

	const n = 300
	for i := 0; i < n; i++ {
		w.Record(ctx, &core.Event{TaskID: "tsk_a", Type: "model.delta", Data: map[string]any{"i": i}}, nil)
		w.Record(ctx, &core.Event{TaskID: "tsk_b", Type: "model.delta", Data: map[string]any{"i": i}}, nil)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for _, task := range []string{"tsk_a", "tsk_b"} {
		evs, err := m.ListEvents(ctx, task, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(evs) != n {
			t.Fatalf("%s: events = %d, want %d", task, len(evs), n)
		}
		for i, ev := range evs {
			if ev.Seq != int64(i+1) {
				t.Fatalf("%s: event %d seq = %d, want %d", task, i, ev.Seq, i+1)
			}
			if ev.Data["i"] != i {
				t.Fatalf("%s: event %d out of order: %v", task, i, ev.Data["i"])
			}
		}
		after, _ := m.ListEvents(ctx, task, int64(n/2), 0)
		for i, ev := range after {
			if ev.Seq != int64(n/2+1+i) {
				t.Fatalf("%s: after %d event %d seq = %d", task, n/2, i, ev.Seq)
			}
		}
	}
}

// gateBatchStore holds every AppendEvents call until gate is closed.
type gateBatchStore struct {
	*store.Memory
	gate    chan struct{}
	entered chan struct{}
}

func (g *gateBatchStore) AppendEvents(ctx context.Context, events []*core.Event) error {
	select {
	case g.entered <- struct{}{}:
	default:
	}
	select {
	case <-g.gate:
	case <-ctx.Done():
		return ctx.Err()
	}
	return g.Memory.AppendEvents(ctx, events)
}

// S30-4: a question/approval event is stored before Record returns, so a
// client reading right after gets it.
func TestEventWriterFlushesQuestionsAndApprovals(t *testing.T) {
	for _, typ := range []string{"question.asked", "approval.requested"} {
		t.Run(typ, func(t *testing.T) {
			m := store.NewMemory()
			gs := &gateBatchStore{Memory: m, gate: make(chan struct{}), entered: make(chan struct{}, 1)}
			w := newEventWriter(func() store.Store { return gs }, eventWriterOptions{tick: time.Hour})
			defer w.Close()

			done := make(chan struct{})
			go func() {
				w.Record(context.Background(), &core.Event{TaskID: "tsk_q", Type: typ}, nil)
				close(done)
			}()
			select {
			case <-gs.entered:
			case <-time.After(5 * time.Second):
				t.Fatal("event never reached the store")
			}
			select {
			case <-done:
				t.Fatal("Record returned before the event was stored")
			case <-time.After(50 * time.Millisecond):
			}
			if evs, _ := m.ListEvents(context.Background(), "tsk_q", 0, 0); len(evs) != 0 {
				t.Fatalf("event readable while the write is held: %d", len(evs))
			}
			close(gs.gate)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("Record did not return after the write")
			}
			evs, _ := m.ListEvents(context.Background(), "tsk_q", 0, 0)
			if len(evs) != 1 || evs[0].Type != typ {
				t.Fatalf("stored = %+v", evs)
			}
		})
	}
}

// S30-5: the notification for a stored event carries its sequence (executor
// wiring is covered by TestExecutorEventNotificationCarriesSequence).
func TestEventWriterNotifiesStoredSequence(t *testing.T) {
	m := store.NewMemory()
	w := newEventWriter(func() store.Store { return m }, eventWriterOptions{tick: time.Hour, batch: 8})
	ctx := context.Background()

	var mu sync.Mutex
	var notes []*core.Event
	notify := func(stored *core.Event) {
		cp := *stored
		mu.Lock()
		notes = append(notes, &cp)
		mu.Unlock()
	}
	for i := 0; i < 100; i++ {
		w.Record(ctx, &core.Event{TaskID: "tsk_n", Type: "model.delta", Data: map[string]any{"i": i}}, notify)
	}
	w.Record(ctx, &core.Event{TaskID: "tsk_n", Type: "task.completed"}, notify)
	w.Close()

	evs, _ := m.ListEvents(ctx, "tsk_n", 0, 0)
	mu.Lock()
	defer mu.Unlock()
	if len(notes) != len(evs) {
		t.Fatalf("notifications = %d, stored = %d", len(notes), len(evs))
	}
	for i := range notes {
		if notes[i].Seq != evs[i].Seq || notes[i].Type != evs[i].Type {
			t.Fatalf("notification %d = %s/%d, stored %s/%d", i, notes[i].Type, notes[i].Seq, evs[i].Type, evs[i].Seq)
		}
	}
}

// S30-6: a full queue drops stream frames but never a record event; Close
// drains everything.
func TestEventWriterBackpressureDropsOnlyStreamFrames(t *testing.T) {
	m := store.NewMemory()
	gs := &gateBatchStore{Memory: m, gate: make(chan struct{}), entered: make(chan struct{}, 1)}
	w := newEventWriter(func() store.Store { return gs }, eventWriterOptions{capacity: 4, batch: 2, tick: time.Hour})
	ctx := context.Background()
	defer w.Close()

	// Two frames wake the worker, which blocks in the store.
	for i := 0; i < 2; i++ {
		w.Record(ctx, &core.Event{TaskID: "tsk_bp", Type: "model.delta"}, nil)
	}
	select {
	case <-gs.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker never reached the store")
	}
	// Fill the queue, then overflow it: the overflow frames are dropped.
	for i := 0; i < 4; i++ {
		w.Record(ctx, &core.Event{TaskID: "tsk_bp", Type: "model.delta"}, nil)
	}
	for i := 0; i < 4; i++ {
		w.Record(ctx, &core.Event{TaskID: "tsk_bp", Type: "model.delta"}, nil)
	}
	// A record event waits for room instead of being dropped.
	recorded := make(chan struct{})
	go func() {
		w.Record(ctx, &core.Event{TaskID: "tsk_bp", Type: "task.completed"}, nil)
		close(recorded)
	}()
	select {
	case <-recorded:
		t.Fatal("record event returned while the queue was full")
	case <-time.After(50 * time.Millisecond):
	}
	close(gs.gate)
	select {
	case <-recorded:
	case <-time.After(5 * time.Second):
		t.Fatal("record event not written")
	}

	evs, _ := m.ListEvents(ctx, "tsk_bp", 0, 0)
	deltas, completed := 0, false
	for i, ev := range evs {
		if ev.Seq != int64(i+1) {
			t.Fatalf("event %d seq = %d, want %d", i, ev.Seq, i+1)
		}
		switch ev.Type {
		case "model.delta":
			deltas++
		case "task.completed":
			completed = true
		}
	}
	if !completed {
		t.Fatal("record event lost")
	}
	if deltas >= 10 {
		t.Fatalf("no stream frame was dropped: %d stored", deltas)
	}
}

// S30-6: Close drains what is still queued, however many batches that takes.
func TestEventWriterCloseDrainsQueue(t *testing.T) {
	m := store.NewMemory()
	gs := &gateBatchStore{Memory: m, gate: make(chan struct{}), entered: make(chan struct{}, 1)}
	w := newEventWriter(func() store.Store { return gs }, eventWriterOptions{tick: time.Hour, batch: 3})
	ctx := context.Background()

	// Three frames wake the worker, which blocks in the store.
	for i := 0; i < 3; i++ {
		w.Record(ctx, &core.Event{TaskID: "tsk_cd", Type: "model.delta"}, nil)
	}
	select {
	case <-gs.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker never reached the store")
	}
	// More than a batch is queued when Close runs.
	for i := 0; i < 7; i++ {
		w.Record(ctx, &core.Event{TaskID: "tsk_cd", Type: "model.delta"}, nil)
	}
	close(gs.gate)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if evs, _ := m.ListEvents(ctx, "tsk_cd", 0, 0); len(evs) != 10 {
		t.Fatalf("drained %d of 10", len(evs))
	}
}

// failingBatchStore refuses the first writes.
type failingBatchStore struct {
	*store.Memory
	mu    sync.Mutex
	fails int
}

func (f *failingBatchStore) AppendEvents(ctx context.Context, events []*core.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fails > 0 {
		f.fails--
		return errors.New("no space left on device")
	}
	return f.Memory.AppendEvents(ctx, events)
}

// A write that failed does not leave later flushes of the task waiting for
// events that will never be stored, and the writer keeps nothing of tasks
// that are done.
func TestEventWriterForgetsSettledTasks(t *testing.T) {
	fs := &failingBatchStore{Memory: store.NewMemory(), fails: 1}
	w := newEventWriter(func() store.Store { return fs }, eventWriterOptions{tick: time.Hour})
	defer w.Close()
	ctx := context.Background()
	for i := range 100 {
		id := "tsk_" + strconv.Itoa(i)
		w.Record(ctx, &core.Event{TaskID: id, Type: "task.started"}, nil)
		w.Record(ctx, &core.Event{TaskID: id, Type: "model.delta"}, nil)
		flushed := make(chan error, 1)
		go func() { flushed <- w.FlushTask(id) }()
		select {
		case err := <-flushed:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("a flush waits for an event whose write failed")
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if n := len(w.queued) + len(w.settled) + len(w.waiters) + len(w.flushing) + len(w.queues); n != 0 {
		t.Errorf("%d entries kept for tasks whose events are all written", n)
	}
}

// Text and other events of a turn can arrive in another order than the
// runtime counted them; the stored numbers have no gap all the same.
func TestEventNumbersHaveNoGap(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	_, task := seedAgentAndTask(t, srv, "hi")
	ctx := context.Background()
	for _, seq := range []int64{1, 3, 2, 4} {
		exec.recordEvent(ctx, task, nil, core.Event{Type: "model.delta", Seq: seq})
	}
	exec.flushEvents(task.ID)
	evs, err := srv.Store.ListEvents(ctx, task.ID, 0, 0)
	if err != nil || len(evs) != 4 {
		t.Fatalf("%d events, %v", len(evs), err)
	}
	for i, ev := range evs {
		if ev.Seq != int64(i+1) {
			t.Errorf("event %d has the number %d", i+1, ev.Seq)
		}
	}
}
