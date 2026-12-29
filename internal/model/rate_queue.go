package model

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"
)

// When a provider limits the rate (429), all requests to it wait together and
// come back in turn. Each conversation and subagent of the daemon used to try
// again by itself: with twenty of them most requests were refused, and the one
// with bad luck, often the conversation itself, gave up while the others worked.
//
// One request goes first when the wait is over. For each that is answered one
// more may be under way at once, until nobody waits or the next refusal.

// rateQueue is what waits for one model at one address with one key. There is
// none while the provider answers everybody.
type rateQueue struct {
	until   time.Time // nobody goes before
	width   int       // how many may be under way
	flying  int       // how many are
	since   time.Time // the last answer, or when the limit came
	waiting []*rateTicket
	timer   *time.Timer
}

// rateTicket is a request's place in the queue, by its first attempt.
type rateTicket struct {
	key     string
	no      int64
	refused int
	turn    chan struct{} // closed when it may go; nil while it does not wait
	in      *rateQueue    // it is one of flying there
}

// rateOutcome is how an attempt ended.
type rateOutcome int

const (
	rateOther    rateOutcome = iota // no answer, or an error of another kind
	rateAnswered                    // the provider took the request
	rateRefused                     // 429: again after a wait
	rateHopeless                    // 429, and no wait that a request may take helps
)

// rateOpen is how many requests under way at once end the queue.
const rateOpen = 32

var rates = struct {
	sync.Mutex
	queues map[string]*rateQueue
	next   int64
}{queues: map[string]*rateQueue{}}

// newRateTicket is the place of a request to be made like req.
func newRateTicket(req *http.Request, modelName string) *rateTicket {
	key := req.URL.Host + req.URL.Path + "\n" + modelName
	for _, h := range []string{"Authorization", "X-Api-Key", "Api-Key", "Chatgpt-Account-Id"} {
		key += "\n" + req.Header.Get(h)
	}
	rates.Lock()
	defer rates.Unlock()
	rates.next++
	return &rateTicket{key: key, no: rates.next}
}

// wait blocks until it is this request's turn. told hears once how long it
// takes at least. When the provider has answered nobody for as long as most,
// it goes at once and finds out itself.
//
// A request that ctx ends returns as well.
func (t *rateTicket) wait(ctx context.Context, most time.Duration, told func(time.Duration)) {
	rates.Lock()
	q := rates.queues[t.key]
	if q == nil {
		rates.Unlock()
		return
	}
	t.turn = make(chan struct{})
	turn := t.turn
	at, _ := slices.BinarySearchFunc(q.waiting, t.no, func(o *rateTicket, no int64) int { return int(o.no - no) })
	q.waiting = slices.Insert(q.waiting, at, t)
	q.admit(t.key)
	left, began := time.Until(q.until), time.Now()
	rates.Unlock()
	if left > 0 && told != nil {
		told(left)
	}
	for {
		rates.Lock()
		since := q.since
		rates.Unlock()
		if began.After(since) {
			since = began
		}
		patience := time.NewTimer(time.Until(since.Add(most)) + time.Millisecond)
		select {
		case <-turn:
			patience.Stop()
			return
		case <-ctx.Done():
			patience.Stop()
			t.leave(q)
			return
		case <-patience.C:
			rates.Lock()
			over := time.Since(q.since) >= most
			rates.Unlock()
			if over {
				t.leave(q)
				return
			}
		}
	}
}

// leave gives up the place, or the turn that came at the same moment.
func (t *rateTicket) leave(q *rateQueue) {
	rates.Lock()
	defer rates.Unlock()
	if i := slices.Index(q.waiting, t); i >= 0 {
		q.waiting = slices.Delete(q.waiting, i, i+1)
	} else if t.in != nil {
		t.in = nil
		q.flying--
	}
	q.admit(t.key)
}

// done says how the attempt ended. wait is how long nobody should ask again.
func (t *rateTicket) done(how rateOutcome, wait time.Duration) {
	rates.Lock()
	defer rates.Unlock()
	q := rates.queues[t.key]
	counted := q != nil && t.in == q
	if counted {
		q.flying--
	}
	t.in = nil
	switch {
	case how == rateRefused:
		if t.refused++; t.refused%3 == 0 { // a request that is itself too much must not keep the others waiting
			rates.next++
			t.no = rates.next
		}
		if q == nil {
			q = &rateQueue{since: time.Now()}
			rates.queues[t.key] = q
		}
		q.width = 1
		if until := time.Now().Add(wait); until.After(q.until) {
			q.until = until
		}
	case q == nil:
		return
	case how == rateAnswered:
		q.since = time.Now()
		if counted {
			q.width++
		}
	case how == rateHopeless:
		q.width, q.until = rateOpen, time.Time{} // each is to hear it from the provider
	}
	q.admit(t.key)
}

// admit lets go who may, and ends a queue that nobody needs. rates is locked.
func (q *rateQueue) admit(key string) {
	if left := time.Until(q.until); left > 0 {
		if q.timer != nil {
			q.timer.Stop()
		}
		q.timer = time.AfterFunc(left, func() {
			rates.Lock()
			defer rates.Unlock()
			q.admit(key)
		})
		return
	}
	for len(q.waiting) > 0 && (q.flying < q.width || q.width >= rateOpen) {
		t := q.waiting[0]
		q.waiting = q.waiting[1:]
		t.in = q
		q.flying++
		close(t.turn)
	}
	if len(q.waiting) == 0 && (q.flying == 0 || q.width >= rateOpen) && rates.queues[key] == q {
		delete(rates.queues, key)
	}
}
