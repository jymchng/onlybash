package api

// Lightweight task/session/agent change notifications (PRD-002).
//
// GET /v1/events/stream is an SSE notification stream: when a task or
// session changes, subscribers get a small JSON notification instead of
// polling list endpoints. Subscribers that prefer the older polling model
// are unaffected. Notifications are hints; clients still fetch what they
// need (GET /v1/tasks/{id}, /subagents, ...).

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
)

// Notification is one change event on /v1/events/stream.
type Notification struct {
	Type      string `json:"type"` // task.changed, session.changed, agent.changed
	TaskID    string `json:"task_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	// ScheduleID names the schedule of schedule.changed (PRD-063).
	ScheduleID string `json:"schedule_id,omitempty"`
	AgentID    string `json:"agent_id,omitempty"`
	State      string `json:"state,omitempty"`
	Seq        int64  `json:"seq,omitempty"`
	At         string `json:"at,omitempty"`
	// Others, of session.viewers, is how many other terminals show the
	// session this stream's terminal shows.
	Others int `json:"others,omitempty"`
	// Goal, of goal.checked, is the check that ended the /goal of an idle
	// session: no turn is there to tell it.
	Goal *GoalEnd `json:"goal,omitempty"`
	// By is the terminal that did it, of a session.changed with the state
	// "rewound": the conversation went back to an earlier message, or had what a
	// summary replaced given back.
	By string `json:"by,omitempty"`
}

// GoalEnd has the names of the event goal.checked.
type GoalEnd struct {
	Goal       string `json:"goal"`
	Met        bool   `json:"met"`
	Limit      bool   `json:"limit"`
	Impossible bool   `json:"impossible"`
	Reason     string `json:"reason"`
	Turns      int    `json:"turns"`
	ElapsedMS  int64  `json:"elapsed_ms"`
}

// notificationHub fans change notifications out to stream subscribers.
type notificationHub struct {
	mu      sync.Mutex
	subs    map[chan *noteBatch]struct{}
	viewers map[*viewer]struct{} // viewers.go
	end     chan struct{}        // closed when the server stops
	// pending gathers what follows shortly after the last delivery. Guarded
	// by mu, as is gathering, which says that a delivery is planned.
	pending   *noteBatch
	gathering bool
}

// noteGather is how long notifications gather after one was delivered. A run
// changes its task at every event; without this each of them would wake every
// subscriber, whose client looks at most every 100 ms.
const noteGather = 50 * time.Millisecond

// noteBatch is notifications delivered together. The subscribers share it, and
// the frames, which are encoded once.
type noteBatch struct {
	notes  []Notification
	encode sync.Once
	frames [][]byte
}

func newNotificationHub() *notificationHub {
	return &notificationHub{subs: map[chan *noteBatch]struct{}{}, viewers: map[*viewer]struct{}{}, end: make(chan struct{})}
}

// EndNotificationStreams ends every notification stream, open or still to
// come. They have no end of their own, and a stopping server would wait for
// them. Call it once.
func (s *Server) EndNotificationStreams() {
	if s.notes != nil {
		close(s.notes.end)
	}
}

func (h *notificationHub) subscribe() chan *noteBatch {
	ch := make(chan *noteBatch, 32)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *notificationHub) unsubscribe(ch chan *noteBatch) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

// publish delivers n to every subscriber without blocking: a slow subscriber
// drops notifications and catches up with its next fetch or reconciliation
// poll. The first goes out at once; those that follow within noteGather go
// together, and of several that differ only in their sequence the newest.
func (h *notificationHub) publish(n Notification) {
	if n.At == "" {
		n.At = time.Now().UTC().Format(time.RFC3339Nano)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) == 0 {
		return
	}
	if !h.gathering {
		h.gathering = true
		h.deliverLocked(&noteBatch{notes: []Notification{n}})
		time.AfterFunc(noteGather, h.gathered)
		return
	}
	if h.pending == nil {
		h.pending = &noteBatch{}
	}
	h.pending.add(n)
}

// gathered delivers what came since the last delivery and goes on gathering
// until nothing comes.
func (h *notificationHub) gathered() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pending == nil {
		h.gathering = false
		return
	}
	h.deliverLocked(h.pending)
	h.pending = nil
	time.AfterFunc(noteGather, h.gathered)
}

func (h *notificationHub) deliverLocked(b *noteBatch) {
	for ch := range h.subs {
		select {
		case ch <- b:
		default:
		}
	}
}

func (b *noteBatch) add(n Notification) {
	same := n
	for i := len(b.notes) - 1; i >= 0 && len(b.notes)-i <= 64; i-- {
		same.Seq, same.At = b.notes[i].Seq, b.notes[i].At
		if b.notes[i] == same {
			b.notes = slices.Delete(b.notes, i, i+1)
			break
		}
	}
	b.notes = append(b.notes, n)
}

// frame is the i-th notification as a data frame.
func (b *noteBatch) frame(i int) []byte {
	b.encode.Do(func() {
		b.frames = make([][]byte, len(b.notes))
		for i, n := range b.notes {
			body, _ := json.Marshal(n) // strings and numbers: it cannot fail
			b.frames[i] = append(append(slices.Clone(sseData), body...), sseEnd...)
		}
	})
	return b.frames[i]
}

// PublishNotification sends a change notification to stream subscribers.
// It is safe to call from any goroutine; a nil hub is a no-op.
//
//go:noinline
func (s *Server) PublishNotification(n Notification) {
	if s == nil || s.notes == nil {
		return
	}
	s.notes.publish(n)
}

// streamNotifications serves GET /v1/events/stream.
func (s *Server) streamNotifications(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		respondError(w, r, errBadRequest("streaming unsupported by this server"))
		return
	}
	// session_id may list several ids, comma-separated (one stream per
	// remote host follows all its mirrored sessions, PRD-012).
	sessionSet := map[string]bool{}
	for _, id := range strings.Split(r.URL.Query().Get("session_id"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			sessionSet[id] = true
		}
	}
	agentFilter := r.URL.Query().Get("agent_id")
	calls.SetHeader(w.Header(), "Content-Type", "text/event-stream")
	calls.SetHeader(w.Header(), "Cache-Control", "no-cache")
	calls.SetHeader(w.Header(), "Connection", "keep-alive")
	calls.SetHeader(w.Header(), "X-Accel-Buffering", "no")
	if s.notes == nil {
		s.notes = newNotificationHub()
	}
	// First, so that who sees the answer misses nothing from then on.
	ch := s.notes.subscribe()
	defer s.notes.unsubscribe(ch)
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	// A terminal says which session it shows, and hears of others that do.
	v := &viewer{}
	if t, sid := r.URL.Query().Get("terminal"), r.URL.Query().Get("viewing"); t != "" && sid != "" {
		v = s.notes.addViewer(t, sid)
		defer s.notes.removeViewer(v)
		if s.viewed != nil {
			s.viewed(sid)
		}
	}
	sw := newSSEWriter(w)
	defer sw.release()
	ping := time.NewTicker(ssePingInterval)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.notes.end:
			return
		case <-ping.C:
			if v.terminal != "" {
				s.notes.expire(v)
			}
			_ = sw.ping()
			flusher.Flush()
		case <-v.changed: // nil, so never, for any other client
			if n, news := s.notes.others(v); news {
				_ = sw.data(Notification{Type: "session.viewers", SessionID: v.session, Others: n, At: time.Now().UTC().Format(time.RFC3339Nano)})
				_ = sw.flush()
				flusher.Flush()
			}
		case b := <-ch:
			some := false
			for i, n := range b.notes {
				if len(sessionSet) > 0 && !sessionSet[n.SessionID] || agentFilter != "" && n.AgentID != agentFilter {
					continue
				}
				some = true
				_, _ = sw.bw.Write(b.frame(i))
			}
			if some {
				_ = sw.flush()
				flusher.Flush()
			}
		}
	}
}
