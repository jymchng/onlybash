package server

// Batched event persistence (PRD-030).
//
// Every event of a run used to be one synchronous store write on the model's
// streaming path. The executor now hands each event to one eventWriter per
// server, which groups them per task and stores a group with one
// EventBatchStore.AppendEvents call. A single writer per task assigns
// contiguous sequences, stream frames may be dropped under backpressure (the
// final text reconciles them), and record events - questions and approvals
// included - are stored before Record returns.

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

const (
	// defaultEventQueue bounds the events waiting to be written.
	defaultEventQueue = 4096
	// defaultEventBatch is the number of waiting events that triggers a write.
	defaultEventBatch = 64
	// maxEventBatch bounds one write. Every write waits its turn at the store,
	// so the events of hundreds of turns that wait at once go in together.
	maxEventBatch = 512
	// defaultEventTick is how long a partial batch may wait.
	defaultEventTick = 10 * time.Millisecond
	// closeWait is how long a server that stops waits for its last events to be
	// stored when the database is away.
	closeWait = 5 * time.Second
)

// eventWriterOptions tune an eventWriter; zero values use the defaults.
type eventWriterOptions struct {
	capacity int
	batch    int
	tick     time.Duration
}

// pendingEvent is one event waiting for, or being, written.
type pendingEvent struct {
	ev     *core.Event
	notify func(*core.Event) // called with the stored event once it is written
	done   chan error        // non-nil when the caller waits for the outcome
}

// eventWaiter is one FlushTask caller waiting for a task's queue to drain.
type eventWaiter struct {
	target int64 // events of the task enqueued when the flush was asked
	ch     chan error
}

// eventWriter batches a server's events into store writes. It is safe for
// concurrent use; the zero value is not usable, use newEventWriter.
type eventWriter struct {
	st   func() store.Store // read per write: the server's store can be replaced
	opts eventWriterOptions

	mu sync.Mutex
	// queues holds each task's events in call order; order lists the tasks
	// with queued events, rotated so no task starves the others.
	queues map[string][]*pendingEvent
	order  []string
	total  int
	// queued counts a task's events, settled those whose write has ended, well
	// or not. A task whose counts meet is forgotten.
	queued  map[string]int64
	settled map[string]int64
	// flushing marks tasks a FlushTask (or a record event) must drain;
	// waiters are resolved when the task's queue is empty and its target
	// count is settled. space is closed and replaced whenever room frees.
	flushing map[string]bool
	waiters  map[string][]eventWaiter
	space    chan struct{}
	closed   bool
	started  bool

	// ctx ends some time after Close: until then a write waits for a database
	// that is away.
	ctx    context.Context
	giveUp context.CancelFunc

	wake chan struct{}
	stop chan struct{}
	done chan struct{}
}

func newEventWriter(st func() store.Store, opts eventWriterOptions) *eventWriter {
	if opts.capacity <= 0 {
		opts.capacity = defaultEventQueue
	}
	if opts.batch <= 0 {
		opts.batch = defaultEventBatch
	}
	if opts.tick <= 0 {
		opts.tick = defaultEventTick
	}
	ctx, giveUp := context.WithCancel(store.Patient(context.Background()))
	return &eventWriter{
		ctx:      ctx,
		giveUp:   giveUp,
		st:       st,
		opts:     opts,
		queues:   make(map[string][]*pendingEvent),
		queued:   make(map[string]int64),
		settled:  make(map[string]int64),
		flushing: make(map[string]bool),
		waiters:  make(map[string][]eventWaiter),
		space:    make(chan struct{}),
		wake:     make(chan struct{}, 1),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}
}

// eventDurable reports whether ev must be stored before Record returns:
// everything that is not a stream frame (PRD-029), and every approval or
// question event.
func eventDurable(ev *core.Event) bool {
	if ev == nil {
		return true
	}
	if !core.EventIsStreamFrame(ev) {
		return true
	}
	return strings.HasPrefix(ev.Type, "approval.") || strings.HasPrefix(ev.Type, "question.")
}

// Record queues ev for persistence. notify, when non-nil, is called with the
// stored event (its sequence assigned) once the write succeeds.
//
// Record returns once a record event is stored. Stream frames may return
// before their write, or be dropped when the queue is full: the final text
// reconciles what they drew. Record events wait for room instead (until ctx
// ends), so a full queue never drops them. Nothing is accepted after Close.
func (w *eventWriter) Record(ctx context.Context, ev *core.Event, notify func(*core.Event)) {
	if ev == nil {
		return
	}
	durable := eventDurable(ev)
	p := &pendingEvent{ev: ev, notify: notify}
	if durable {
		p.done = make(chan error, 1)
	}

	w.mu.Lock()
	for !w.closed && w.total >= w.opts.capacity {
		if !durable {
			w.mu.Unlock()
			return // backpressure drops stream frames only
		}
		space := w.space
		w.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-space:
		}
		w.mu.Lock()
	}
	if w.closed {
		// The writer is draining for shutdown; nothing new is accepted.
		w.mu.Unlock()
		return
	}
	w.startLocked()
	w.enqueueLocked(p)
	if durable {
		w.flushing[ev.TaskID] = true
		w.wakeLocked()
	} else if w.total >= w.opts.batch {
		w.wakeLocked()
	}
	w.mu.Unlock()

	if durable {
		<-p.done
	}
}

// FlushTask stores the task's queued events and returns when they are written.
func (w *eventWriter) FlushTask(taskID string) error {
	w.mu.Lock()
	target := w.queued[taskID]
	if len(w.queues[taskID]) == 0 && w.settled[taskID] >= target {
		w.mu.Unlock()
		return nil
	}
	ch := make(chan error, 1)
	w.waiters[taskID] = append(w.waiters[taskID], eventWaiter{target: target, ch: ch})
	w.flushing[taskID] = true
	w.wakeLocked()
	w.mu.Unlock()
	return <-ch
}

// pending reports whether events of the task wait to be stored.
func (w *eventWriter) pending(taskID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.settled[taskID] < w.queued[taskID]
}

// Close drains every queued event and stops the writer. It is idempotent.
func (w *eventWriter) Close() error {
	w.mu.Lock()
	if w.closed {
		started := w.started
		w.mu.Unlock()
		if started {
			<-w.done
		}
		return nil
	}
	w.closed = true
	w.notifySpaceLocked() // release record events waiting for room
	started := w.started
	if started {
		close(w.stop)
	}
	w.mu.Unlock()
	defer w.giveUp()
	if started {
		defer time.AfterFunc(closeWait, w.giveUp).Stop()
		<-w.done
	}
	return nil
}

// appendEvents stores events in one call when the store supports batching,
// and in order otherwise.
func appendEvents(ctx context.Context, st store.Store, events []*core.Event) error {
	if st == nil {
		return nil
	}
	if b, ok := st.(store.EventBatchStore); ok {
		return b.AppendEvents(ctx, events)
	}
	for _, ev := range events {
		if err := st.AppendEvent(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}

func (w *eventWriter) startLocked() {
	if w.started {
		return
	}
	w.started = true
	go w.run()
}

func (w *eventWriter) enqueueLocked(p *pendingEvent) {
	task := p.ev.TaskID
	if _, ok := w.queues[task]; !ok {
		w.order = append(w.order, task)
	}
	w.queues[task] = append(w.queues[task], p)
	w.queued[task]++
	w.total++
}

func (w *eventWriter) wakeLocked() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// notifySpaceLocked wakes record events waiting for room. Hold mu.
func (w *eventWriter) notifySpaceLocked() {
	close(w.space)
	w.space = make(chan struct{})
}

// takeLocked removes up to most events, round-robin across tasks so one long
// stream cannot starve another task's events. Hold mu.
func (w *eventWriter) takeLocked(most int) []*pendingEvent {
	out := make([]*pendingEvent, 0, min(most, w.total))
	for len(out) < most && len(w.order) > 0 {
		task := w.order[0]
		w.order = w.order[1:]
		q := w.queues[task]
		n := min(most-len(out), len(q))
		out = append(out, q[:n]...)
		q = q[n:]
		if len(q) > 0 {
			w.queues[task] = q
			w.order = append(w.order, task)
		} else {
			delete(w.queues, task)
		}
	}
	w.total -= len(out)
	w.notifySpaceLocked()
	return out
}

// flushPendingLocked reports whether a task asked for a flush still has
// queued events. Hold mu.
func (w *eventWriter) flushPendingLocked() bool {
	for task := range w.flushing {
		if len(w.queues[task]) > 0 {
			return true
		}
	}
	return false
}

func (w *eventWriter) run() {
	ticker := time.NewTicker(w.opts.tick)
	defer ticker.Stop()
	for {
		select {
		case <-w.stop:
			w.drain(true)
			close(w.done)
			return
		case <-ticker.C:
			w.drain(false)
		case <-w.wake:
			w.drain(false)
		}
	}
}

// drain writes batches until the queue is below the batch size and no flush is
// pending, or - when all is set (a closing writer) - until nothing is queued.
func (w *eventWriter) drain(all bool) {
	for {
		w.mu.Lock()
		if w.total == 0 {
			w.mu.Unlock()
			return
		}
		batch := w.takeLocked(max(w.opts.batch, maxEventBatch))
		w.mu.Unlock()
		w.write(batch)
		w.mu.Lock()
		more := all || w.total >= w.opts.batch || w.flushPendingLocked()
		w.mu.Unlock()
		if !more {
			return
		}
	}
}

// write stores one batch and reports the outcome to its waiters.
func (w *eventWriter) write(batch []*pendingEvent) {
	events := make([]*core.Event, len(batch))
	for i, p := range batch {
		events[i] = p.ev
	}
	err := appendEvents(w.ctx, w.st(), events)

	type flushResult struct {
		ch  chan error
		err error
	}
	var results []flushResult

	w.mu.Lock()
	touched := make(map[string]struct{}, len(batch))
	for _, p := range batch {
		touched[p.ev.TaskID] = struct{}{}
		w.settled[p.ev.TaskID]++
	}
	for task := range touched {
		if err != nil {
			for _, wt := range w.waiters[task] {
				results = append(results, flushResult{ch: wt.ch, err: err})
			}
			delete(w.waiters, task)
			delete(w.flushing, task)
			continue
		}
		if len(w.queues[task]) > 0 {
			continue
		}
		ws := w.waiters[task]
		keep := ws[:0]
		for _, wt := range ws {
			if w.settled[task] >= wt.target {
				results = append(results, flushResult{ch: wt.ch})
			} else {
				keep = append(keep, wt)
			}
		}
		if len(keep) == 0 {
			delete(w.waiters, task)
			delete(w.flushing, task)
		} else {
			w.waiters[task] = keep
		}
	}
	for task := range touched { // every waiter of these is answered above
		if w.settled[task] >= w.queued[task] {
			delete(w.settled, task)
			delete(w.queued, task)
		}
	}
	w.mu.Unlock()

	if err != nil {
		slog.Warn("append events", "count", len(batch), "err", err)
	}
	for _, p := range batch {
		if err == nil && p.notify != nil {
			p.notify(p.ev)
		}
		if p.done != nil {
			p.done <- err
		}
	}
	for _, r := range results {
		r.ch <- r.err
	}
}
