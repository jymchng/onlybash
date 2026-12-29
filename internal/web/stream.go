package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// pingEvery keeps proxies from ending a silent stream, and finds out browsers
// that are gone.
var pingEvery = 15 * time.Second

// sse writes one browser's stream. Its methods may be called from several
// goroutines.
type sse struct {
	mu  sync.Mutex
	w   http.ResponseWriter
	ctl *http.ResponseController
	end context.CancelFunc
}

// openSSE starts a stream for the device, which done ends. ctx is over when
// the browser is gone, reads nothing any more, or was signed out.
func (s *Server) openSSE(w http.ResponseWriter, r *http.Request) (out *sse, ctx context.Context, done func(), err error) {
	ctx, cancel := context.WithCancel(r.Context())
	place := s.streams.add(deviceOf(r).ID, cancel)
	if place == nil {
		cancel()
		return nil, nil, nil, slowDown(30)
	}
	out = &sse{w: w, ctl: http.NewResponseController(w), end: cancel}
	calls.SetHeader(w.Header(), "Content-Type", "text/event-stream")
	calls.SetHeader(w.Header(), "Cache-Control", "no-store")
	calls.SetHeader(w.Header(), "X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	out.write([]byte("retry: 1000\n\n"))
	go func() {
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				out.write([]byte(": ping\n\n"))
			}
		}
	}()
	return out, ctx, func() {
		cancel()
		s.streams.remove(place)
		out.mu.Lock() // no ping is under way when the handler returns
		out.w = nil
		out.mu.Unlock()
	}, nil
}

func (o *sse) write(b []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.w == nil {
		return
	}
	_ = o.ctl.SetWriteDeadline(time.Now().Add(streamWrite))
	_, err := o.w.Write(b)
	if err == nil {
		err = o.ctl.Flush()
	}
	if err != nil {
		o.end()
	}
}

// send writes one frame; seq is 0 for a stream without sequences.
func (o *sse) send(seq int64, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	var f []byte
	if seq > 0 {
		f = append(strconv.AppendInt([]byte("id: "), seq, 10), '\n')
	}
	o.write(append(append(append(f, "data: "...), b...), "\n\n"...))
}

// taskStream is GET /v1/tasks/{id}/events/stream. It goes on over a restart of
// the daemon from the last event that it passed on.
func (s *Server) taskStream(w http.ResponseWriter, r *http.Request) error {
	after := r.URL.Query().Get("after_seq")
	if after == "" {
		after = r.Header.Get("Last-Event-ID")
	}
	from := int64(0)
	if after != "" {
		n, err := strconv.ParseInt(after, 10, 64)
		if err != nil || n < 0 {
			return refuse(http.StatusBadRequest, "invalid_request", "after_seq must be a number.")
		}
		from = n
	}
	id := r.PathValue("id")
	if _, err := s.api.GetTask(r.Context(), id); err != nil {
		return err
	}
	out, ctx, done, err := s.openSSE(w, r)
	if err != nil {
		return err
	}
	defer done()
	_ = s.api.FollowEvents(ctx, id, from, func(ev *core.Event) { out.send(ev.Seq, viewEvent(ev)) })
	return nil
}

// news is the daemon's change notifications, read once for all browsers.
type news struct {
	mu    sync.Mutex
	subs  map[chan client.Notification]struct{}
	first chan struct{} // told when somebody listens
	stop  func()        // ends the daemon's stream when nobody does any more
}

const reload = "web.reload"

func (n *news) add() chan client.Notification {
	ch := make(chan client.Notification, 64)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.subs == nil {
		n.subs = map[chan client.Notification]struct{}{}
	}
	n.subs[ch] = struct{}{}
	select {
	case n.first <- struct{}{}:
	default:
	}
	return ch
}

func (n *news) remove(ch chan client.Notification) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if delete(n.subs, ch); len(n.subs) == 0 && n.stop != nil {
		n.stop()
	}
}

// listening is ctx for as long as there is a browser to tell; done when there
// is none.
func (n *news) listening(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.stop = cancel; len(n.subs) == 0 {
		cancel()
	}
	return ctx, cancel
}

// tell passes x on. A browser that is behind loses what it has not read, and
// is told to read everything again.
func (n *news) tell(x client.Notification) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for ch := range n.subs {
		select {
		case ch <- x:
			continue
		default:
		}
		for len(ch) > 0 {
			select {
			case <-ch:
			default:
			}
		}
		ch <- client.Notification{Type: reload} // only tell sends, so there is room
	}
}

// follow reads the daemon's notifications until ctx ends, while a browser
// listens: a daemon that nobody uses may end.
func (n *news) follow(ctx context.Context, api *client.Client) {
	for ctx.Err() == nil {
		on, cancel := n.listening(ctx)
		if on.Err() != nil {
			select {
			case <-ctx.Done():
				return
			case <-n.first:
				continue
			}
		}
		st, err := api.StreamNotifications(on, nil)
		if err == nil && st.Status == http.StatusOK {
			n.tell(client.Notification{Type: reload}) // of what came meanwhile nobody was told
			for x := range st.Notifications {
				n.tell(x)
			}
			st.Close()
		}
		cancel()
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// changes is GET /v1/events/stream.
func (s *Server) changes(w http.ResponseWriter, r *http.Request) error {
	session := r.URL.Query().Get("session_id")
	ch := s.news.add() // first, so that who sees the answer misses nothing from then on
	defer s.news.remove(ch)
	out, ctx, done, err := s.openSSE(w, r)
	if err != nil {
		return err
	}
	defer done()
	for {
		select {
		case <-ctx.Done():
			return nil
		case n := <-ch:
			if n.Type == reload || n.Type == "daemon.handover" || (n.Type == "task.changed" || n.Type == "session.changed") && (session == "" || n.SessionID == session) {
				out.send(0, client.Notification{Type: n.Type, TaskID: n.TaskID, SessionID: n.SessionID, State: n.State, Seq: n.Seq, At: n.At})
			}
		}
	}
}
