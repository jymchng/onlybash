package store

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// PostgreSQL tells nobody that an event is there. The server that stores a
// task's events wakes its own readers and hands them the events, without a
// query for each of them; for a task that another server runs the database is
// looked at again and again (card #481).

const (
	// remoteEventPoll is how often a reader looks for events of a task that
	// this process has stored none of: another server runs it, or nobody yet.
	// While nothing comes it looks less and less often.
	remoteEventPoll    = 250 * time.Millisecond
	remoteEventPollMax = time.Second
	// tailQuiet: when the events of a task that this process runs pause for so
	// long, a reader looks into the database, and again after as long. Another
	// server may have the task now.
	tailQuiet = 2 * time.Second
	// tailWatched is how long after its last reader a task's events are kept.
	tailWatched = 5 * time.Second
	// tailIdle is how long a task without events or readers is remembered.
	tailIdle = time.Minute
	// tailEvents are the most events kept for one task.
	tailEvents = 256
)

// eventTails are the newest events of the tasks whose events this process
// stores. The zero value is ready to use.
type eventTails struct {
	mu    sync.Mutex
	tasks map[string]*eventTail
	swept time.Time
}

type eventTail struct {
	// events are all of the task's after the sequence from, up to last.
	events     []*core.Event
	from, last int64
	stored     time.Time // the last events; zero: none by this process
	read       time.Time // the last reader left
	readers    int
	news       chan struct{} // closed when there are more
}

func (t *eventTails) tailLocked(task string) *eventTail {
	tail := t.tasks[task]
	if tail == nil {
		if t.tasks == nil {
			t.tasks = map[string]*eventTail{}
		}
		tail = &eventTail{news: make(chan struct{})}
		t.tasks[task] = tail
	}
	return tail
}

// add notes the events of one task that were just committed, in order; before
// is the task's last sequence until then. The events are its own to keep.
func (t *eventTails) add(task string, before int64, events []*core.Event) {
	now, last := time.Now(), events[len(events)-1].Seq
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sweepLocked(now)
	tail := t.tailLocked(task)
	if last <= tail.last && !tail.stored.IsZero() {
		return // a later commit was quicker to say so, and readers ask the database
	}
	if before != tail.last || tail.stored.IsZero() {
		tail.events, tail.from = nil, before // some in between are not from here
	}
	if tail.readers > 0 || now.Sub(tail.read) < tailWatched {
		tail.events = append(tail.events, events...)
		if n := len(tail.events) - tailEvents; n > 0 {
			tail.from = tail.events[n-1].Seq
			tail.events = slices.Delete(tail.events, 0, n)
		}
	} else {
		tail.events, tail.from = nil, last
	}
	tail.last, tail.stored = last, now
	close(tail.news)
	tail.news = make(chan struct{})
}

// sweepLocked forgets the tasks that nothing happens to any more.
func (t *eventTails) sweepLocked(now time.Time) {
	if now.Sub(t.swept) < tailIdle/2 {
		return
	}
	t.swept = now
	for id, tail := range t.tasks {
		if tail.readers == 0 && now.Sub(tail.stored) > tailIdle && now.Sub(tail.read) > tailIdle {
			delete(t.tasks, id)
		}
	}
}

// enter counts a reader of the task.
func (t *eventTails) enter(task string) *eventTail {
	t.mu.Lock()
	defer t.mu.Unlock()
	tail := t.tailLocked(task)
	tail.readers++
	return tail
}

func (t *eventTails) leave(tail *eventTail) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tail.readers--
	tail.read = time.Now()
}

// after returns the kept events after a sequence. known is false when only the
// database can say what there is. news closes when there are more.
func (t *eventTails) after(tail *eventTail, seq int64, limit int) (events []*core.Event, known, own bool, news <-chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	own, news = !tail.stored.IsZero(), tail.news
	if !own || seq < tail.from {
		return nil, false, own, news
	}
	for _, e := range tail.events {
		if e.Seq > seq && (limit <= 0 || len(events) < limit) {
			events = append(events, cloneEvent(e))
		}
	}
	return events, len(events) > 0 || time.Since(tail.stored) < tailQuiet, own, news
}

var _ EventNotifier = (*Postgres)(nil)

// WaitEvents implements EventNotifier.
func (p *Postgres) WaitEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error) {
	tail := p.tails.enter(taskID)
	defer p.tails.leave(tail)
	for remote := remoteEventPoll; ; remote = min(2*remote, remoteEventPollMax) {
		if err := ctx.Err(); err != nil {
			return nil, err // as ListEvents, also when there are events
		}
		events, known, own, news := p.tails.after(tail, afterSeq, limit)
		if len(events) > 0 {
			return events, nil
		}
		if !known {
			found, err := p.ListEvents(ctx, taskID, afterSeq, limit)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, errs.Errorf("wait for events of %s: %w", taskID, err)
			}
			if len(found) > 0 {
				return found, nil
			}
		}
		look := remote
		if own {
			look = tailQuiet
		}
		if err := waitNews(ctx, news, look); err != nil {
			return nil, err
		}
	}
}

// waitNews waits for news, but no longer than until the next look.
func waitNews(ctx context.Context, news <-chan struct{}, look time.Duration) error {
	again := time.NewTimer(look)
	defer again.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-news:
	case <-again.C:
	}
	return nil
}
