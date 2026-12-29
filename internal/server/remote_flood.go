package server

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// A session on a host starts turns and writes messages as it likes, and each
// is a notice here. A few come through as they are, and one more for each
// message that goes there from here. After that they are put together, for
// longer and longer while they do not stop. Tests shorten the times.
var (
	floodEvery = time.Minute // one more may come through
	floodMost  = 10 * time.Minute
)

const (
	floodBurst  = 10
	floodNewest = 3 // of those put together, in full
)

// noticeGate holds back notices of sessions on hosts.
type noticeGate struct {
	mu     sync.Mutex
	flows  map[noticeWay]*noticeFlow
	closed bool
}

type noticeWay struct{ to, mirror string }

type noticeFlow struct {
	free  float64 // how many may come through now
	at    time.Time
	pause time.Duration
	held  *heldNotices // nil when nothing waits
}

// heldNotices is what waits to be told in one notice.
type heldNotices struct {
	since           time.Time
	turns, messages int
	newest          []string
	last            map[string]any
	fallback        string
	mirror          *core.Session
	timer           *time.Timer
}

// flow is the flow of way, with what became free since. g.mu is held.
func (g *noticeGate) flow(way noticeWay) *noticeFlow {
	now := time.Now()
	f := g.flows[way]
	if f == nil {
		for w, old := range g.flows { // those that were quiet are as good as new
			if old.held == nil && now.Sub(old.at) > floodBurst*floodEvery {
				delete(g.flows, w)
			}
		}
		if g.flows == nil {
			g.flows = map[noticeWay]*noticeFlow{}
		}
		f = &noticeFlow{free: floodBurst, at: now, pause: floodEvery}
		g.flows[way] = f
	}
	f.free = min(floodBurst, f.free+float64(now.Sub(f.at))/float64(floodEvery))
	f.at = now
	return f
}

// asked lets one more through: a session here writes to the mirrored one and
// waits for what it answers.
func (g *noticeGate) asked(to, mirror string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.flow(noticeWay{to, mirror})
	f.free = min(floodBurst, f.free+1)
}

// hold takes a notice that is told later with others, by tell. It reports
// false for one that may come through.
func (g *noticeGate) hold(to, fallback string, mirror *core.Session, notice string, data map[string]any, tell func(*heldNotices)) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.flow(noticeWay{to, mirror.ID})
	if f.held == nil && (f.free >= 1 || g.closed) {
		f.free--
		f.pause = floodEvery
		return false
	}
	h := f.held
	if h == nil {
		h = &heldNotices{since: time.Now()}
		f.held = h
	}
	if data["kind"] == "message" {
		h.messages++
	} else {
		h.turns++
	}
	h.newest = append(h.newest, notice)
	h.newest = slices.Clone(h.newest[max(0, len(h.newest)-floodNewest):])
	h.last, h.fallback, h.mirror = data, fallback, mirror
	release := func() {
		g.mu.Lock()
		if f.held != h || g.closed {
			g.mu.Unlock()
			return
		}
		f.held, f.free, f.at = nil, 0, time.Now()
		g.mu.Unlock()
		tell(h)
	}
	switch {
	case f.free >= 1 && h.timer != nil && h.timer.Stop(): // it was asked for
		go release()
	case h.timer == nil:
		h.timer = time.AfterFunc(f.pause, release)
		f.pause = min(2*f.pause, floodMost)
	}
	return true
}

func (g *noticeGate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	for way, f := range g.flows {
		if h := f.held; h != nil {
			h.timer.Stop()
			slog.Warn("notices of a session on a host were not told before the end", "session_id", way.mirror, "to", way.to, "notices", h.turns+h.messages)
		}
	}
}

// tellHeld tells the session to what was put together.
func (e *Executor) tellHeld(to string, h *heldNotices) {
	if len(h.newest) == h.turns+h.messages && len(h.newest) == 1 {
		e.deliverNow(context.Background(), to, h.fallback, h.mirror, h.newest[0], h.last)
		return
	}
	name := firstNonEmpty(h.mirror.Title, h.mirror.ID)
	many := countHeld(h.turns, h.messages)
	text := fmt.Sprintf("Session %q (%s) on another machine goes on by itself. Since %s: %s, put together here. The newest %d:\n\n%s\n\nThe others are not kept here, only in that session: session_status follows or stops it.",
		name, h.mirror.ID, h.since.Format("15:04:05"), many, len(h.newest), strings.Join(h.newest, "\n\n"))
	summary, _ := h.last["summary"].(string)
	outcome, _ := h.last["outcome"].(string)
	data := map[string]any{"session_id": h.mirror.ID, "name": h.mirror.Title, "kind": core.NoticeSeveral, "outcome": many, "summary": summary, "last_outcome": outcome}
	if id, ok := h.last["task_id"]; ok {
		data["task_id"] = id
	}
	e.deliverNow(context.Background(), to, h.fallback, h.mirror, text, data)
}

// countHeld is "57 turns and 1 message".
func countHeld(turns, messages int) string {
	var parts []string
	for _, p := range []struct {
		n    int
		what string
	}{{turns, "turn"}, {messages, "message"}} {
		switch {
		case p.n == 1:
			parts = append(parts, "1 "+p.what)
		case p.n > 1:
			parts = append(parts, fmt.Sprintf("%d %ss", p.n, p.what))
		}
	}
	return strings.Join(parts, " and ")
}
