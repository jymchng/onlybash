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
	// tailQuietMost is how long at most, while nothing comes: with hundreds of
	// turns that wait for something, looking was half of what the database was
	// asked (card #514).
	tailQuietMost = 15 * time.Second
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
	look       time.Time // when a reader next asks the database
	quiet      time.Duration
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
	tail.look, tail.quiet = now.Add(tailQuiet), tailQuiet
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

// tailView is what is known about a task's events after some sequence.
type tailView struct {
	events []*core.Event
	ask    bool // only the database can say what there is
	own    bool // this process stores the task's events
	news   <-chan struct{}
	look   time.Duration // until the database is to be asked, unless news comes
}

// after returns the kept events after a sequence.
func (t *eventTails) after(tail *eventTail, seq int64, limit int) tailView {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := tailView{own: !tail.stored.IsZero(), news: tail.news}
	if !v.own || seq < tail.from {
		v.ask, v.look = true, tailQuiet
		return v
	}
	for _, e := range tail.events {
		if e.Seq > seq && (limit <= 0 || len(v.events) < limit) {
			v.events = append(v.events, cloneEvent(e))
		}
	}
	now := time.Now()
	if len(v.events) == 0 && !now.Before(tail.look) {
		v.ask = true
		tail.quiet = min(2*tail.quiet, tailQuietMost)
		tail.look = now.Add(tail.quiet)
	}
	v.look = max(time.Until(tail.look), time.Millisecond)
	return v
}

// made notes a task that this process has just created: it has no events, and
// nobody else knows of it.
func (t *eventTails) made(task string) {
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if tail := t.tailLocked(task); tail.stored.IsZero() {
		tail.stored, tail.look, tail.quiet = now, now.Add(tailQuiet), tailQuiet
	}
}

// unasked takes a look back that after gave to a reader whose time ran out
// before the database answered: the next reader looks at once. Readers that
// give up as often as looks are due would else never see what another server
// stored.
func (t *eventTails) unasked(tail *eventTail) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tail.look = time.Now()
}

// lost notes that the database has an event that was not stored here: another
// server runs the task now, and is looked at as often as any other's.
func (t *eventTails) lost(tail *eventTail, seq int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if seq > tail.last {
		tail.stored = time.Time{}
	}
}

// lasts is the last sequence of each task as far as known, else 0: whoever
// uses it has the database check it.
func (t *eventTails) lasts(tasks []string) map[string]int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	last := make(map[string]int64, len(tasks))
	for _, id := range tasks {
		last[id] = 0
		if tail := t.tasks[id]; tail != nil && !tail.stored.IsZero() {
			last[id] = tail.last
		}
	}
	return last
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
		v := p.tails.after(tail, afterSeq, limit)
		if len(v.events) > 0 {
			return v.events, nil
		}
		if v.ask {
			found, err := p.ListEvents(ctx, taskID, afterSeq, limit)
			if err != nil {
				if v.own {
					p.tails.unasked(tail)
				}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, errs.Errorf("wait for events of %s: %w", taskID, err)
			}
			if len(found) > 0 {
				if v.own {
					p.tails.lost(tail, found[len(found)-1].Seq)
				}
				return found, nil
			}
		}
		look := remote
		if v.own {
			look = v.look
		}
		if err := waitNews(ctx, v.news, look); err != nil {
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
