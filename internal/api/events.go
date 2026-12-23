package api

// Lightweight task/session/agent change notifications (PRD-002).
//
// GET /v1/events/stream is an SSE notification stream: when a task or
// session changes, subscribers get a small JSON notification instead of
// polling list endpoints. Subscribers that prefer the older polling model
// are unaffected. Notifications are hints; clients still fetch what they
// need (GET /v1/tasks/{id}, /subagents, ...).

import (
	"net/http"
	"strings"
	"sync"
	"time"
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
}

// notificationHub fans change notifications out to stream subscribers.
type notificationHub struct {
	mu      sync.Mutex
	subs    map[chan Notification]struct{}
	viewers map[*viewer]struct{} // viewers.go
	end     chan struct{}        // closed when the server stops
}

func newNotificationHub() *notificationHub {
	return &notificationHub{subs: map[chan Notification]struct{}{}, viewers: map[*viewer]struct{}{}, end: make(chan struct{})}
}

// EndNotificationStreams ends every notification stream, open or still to
// come. They have no end of their own, and a stopping server would wait for
// them. Call it once.
func (s *Server) EndNotificationStreams() {
	if s.notes != nil {
		close(s.notes.end)
	}
}

func (h *notificationHub) subscribe() chan Notification {
	ch := make(chan Notification, 32)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *notificationHub) unsubscribe(ch chan Notification) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

// publish delivers n to every subscriber without blocking: a slow subscriber
// drops notifications and catches up with its next fetch or reconciliation
// poll.
func (h *notificationHub) publish(n Notification) {
	if n.At == "" {
		n.At = time.Now().UTC().Format(time.RFC3339Nano)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- n:
		default:
		}
	}
}

// PublishNotification sends a change notification to stream subscribers.
// It is safe to call from any goroutine; a nil hub is a no-op.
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
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	if s.notes == nil {
		s.notes = newNotificationHub()
	}
	ch := s.notes.subscribe()
	defer s.notes.unsubscribe(ch)
	// A terminal says which session it shows, and hears of others that do.
	v := &viewer{}
	if t, sid := r.URL.Query().Get("terminal"), r.URL.Query().Get("viewing"); t != "" && sid != "" {
		v = s.notes.addViewer(t, sid)
		defer s.notes.removeViewer(v)
	}
	sw := newSSEWriter(w)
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
		case n := <-ch:
			if len(sessionSet) > 0 && !sessionSet[n.SessionID] {
				continue
			}
			if agentFilter != "" && n.AgentID != agentFilter {
				continue
			}
			if err := sw.data(n); err != nil {
				continue
			}
			_ = sw.flush()
			flusher.Flush()
		}
	}
}
