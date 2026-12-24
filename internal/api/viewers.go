package api

// Which terminals show a conversation (card #196). A terminal names itself
// and its session when it opens GET /v1/events/stream; closing the stream
// ends that. Every request of the terminal carries its id too, so one whose
// connection died without a word is found out: the client asks for something
// at least every 30 s, and one not heard of for viewerTTL no longer counts.

import (
	"net/http"
	"time"
)

// TerminalHeader carries a terminal's id on each of its requests.
const TerminalHeader = "X-OnlyBash-Terminal"

var viewerTTL = 75 * time.Second // two missed requests, and some

// viewer is one stream a terminal watches a session on. The hub's mu guards
// the fields.
type viewer struct {
	_                 [0]func()
	terminal, session string
	seen              time.Time
	gone              bool
	// changed wakes the stream's loop to count again.
	changed chan struct{}
	told    int // the count last sent, -1 for none
}

func (h *notificationHub) addViewer(terminal, session string) *viewer {
	v := &viewer{terminal: terminal, session: session, seen: time.Now(), changed: make(chan struct{}, 1), told: -1}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.viewers[v] = struct{}{}
	h.wakeLocked(session)
	return v
}

// Viewed lists the sessions terminals have open, those included whose
// terminal has been silent.
func (s *Server) Viewed() []string {
	if s.notes == nil {
		return nil
	}
	s.notes.mu.Lock()
	defer s.notes.mu.Unlock()
	var ids []string
	for v := range s.notes.viewers {
		ids = append(ids, v.session)
	}
	return ids
}

func (h *notificationHub) removeViewer(v *viewer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.viewers, v)
	h.wakeLocked(v.session)
}

func (h *notificationHub) wakeLocked(session string) {
	for v := range h.viewers {
		if v.session == session {
			select {
			case v.changed <- struct{}{}:
			default:
			}
		}
	}
}

// others is how many other terminals show v's session, and whether v has
// been told that yet.
func (h *notificationHub) others(v *viewer) (n int, news bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := map[string]bool{v.terminal: true}
	for o := range h.viewers {
		if o.session == v.session && !o.gone && !seen[o.terminal] {
			seen[o.terminal] = true
			n++
		}
	}
	news = n != v.told
	v.told = n
	return n, news
}

// expire stops counting v when its terminal has been silent for too long.
func (h *notificationHub) expire(v *viewer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !v.gone && time.Since(v.seen) > viewerTTL {
		v.gone = true
		h.wakeLocked(v.session)
	}
}

func (h *notificationHub) touch(terminal string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for v := range h.viewers {
		if v.terminal == terminal {
			v.seen = time.Now()
			if v.gone {
				v.gone = false
				h.wakeLocked(v.session)
			}
		}
	}
}

// heardFrom notes that the terminal a request comes from is still there.
func (s *Server) heardFrom(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get(TerminalHeader); id != "" && s.notes != nil {
			s.notes.touch(id)
		}
		next.ServeHTTP(w, r)
	})
}
