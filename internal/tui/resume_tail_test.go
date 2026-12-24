package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

func userEntries(from, to int) []map[string]any {
	var es []map[string]any
	for i := from; i < to; i++ {
		es = append(es, map[string]any{"role": "user", "content": fmt.Sprintf("message number %d", i)})
	}
	return es
}

// windowServer serves a transcript of n user entries by offset/limit, as
// the daemon does, counting requests and the entries sent.
func windowServer(t *testing.T, n int) (*client.Client, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	var reqs, sent atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		lim, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		end := min(n, off+lim)
		reqs.Add(1)
		sent.Add(int64(end - off))
		_ = json.NewEncoder(w).Encode(map[string]any{"entries": userEntries(off, end), "total": n, "offset": off})
	}))
	t.Cleanup(srv.Close)
	return client.New(srv.URL), &reqs, &sent
}

// runCmds executes a command and feeds its message back, as Bubble Tea would.
func runCmds(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	for cmd != nil {
		msg := cmd()
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				m = runCmds(t, m, c)
			}
			return m
		}
		if msg == nil {
			return m
		}
		next, c := m.Update(msg)
		m, cmd = next.(model), c
	}
	return m
}

// PRD-049 S49-3/S49-4: a tail-first resume draws the newest entries and a
// row for the rest; scrolling to the top loads them window by window, in
// order, and the body then equals a full render.
func TestTailFirstResume(t *testing.T) {
	c, reqs, sent := windowServer(t, 1000)
	o := plainOpts()
	o.SessionID, o.Client = "ses_x", c
	o.History, o.HistoryEarlier = userEntries(800, 1000), 800
	m := newModel(o)
	m.width, m.height = 100, 30
	body := stripANSI(m.conversationBody())
	if !strings.Contains(body, "message number 999") || !strings.Contains(body, "800 earlier messages (scroll up to load)") || strings.Contains(body, "message number 799") {
		t.Fatalf("tail render wrong:\n%.400s", body)
	}
	if reqs.Load() != 0 {
		t.Fatal("loaded before any scroll")
	}
	// Scroll up a page at a time until everything is drawn.
	for i := 0; i < 400 && m.earlier != nil; i++ {
		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
		m = runCmds(t, next.(model), cmd)
	}
	if m.earlier != nil || reqs.Load() != 4 || sent.Load() != 800 {
		t.Fatalf("windows: %d requests, %d entries sent, left %v", reqs.Load(), sent.Load(), m.earlier)
	}
	got := stripANSI(m.conversationBody())
	if strings.Index(got, "message number 0\n") > strings.Index(got, "message number 1\n") {
		t.Fatal("windows out of order")
	}
	full := o
	full.History, full.HistoryEarlier = userEntries(0, 1000), 0
	whole := newModel(full)
	want := stripANSI(whole.conversationBody())
	if got != want {
		t.Fatal("body after loading differs from a full render")
	}
	if m.earlierAt != 0 {
		t.Fatal("row index kept")
	}
}

// ctrl+f loads every earlier entry in one request, then searches them.
func TestSearchLoadsEarlierFirst(t *testing.T) {
	c, reqs, _ := windowServer(t, 1000)
	o := plainOpts()
	o.SessionID, o.Client = "ses_x", c
	o.History, o.HistoryEarlier = userEntries(800, 1000), 800
	m := newModel(o)
	m.width, m.height = 100, 30
	m = runCmds(t, m, m.openSearch("message number 17"))
	if m.earlier != nil || reqs.Load() != 1 {
		t.Fatalf("search did not load the rest: %d requests", reqs.Load())
	}
	if f := m.find; f == nil || len(f.matches) == 0 {
		t.Fatal("no match in the earlier entries")
	}
}

// An older server answers a window with the whole transcript: it replaces
// the tail at once.
func TestEarlierFromOlderServer(t *testing.T) {
	o := plainOpts()
	o.SessionID = "ses_x"
	o.History, o.HistoryEarlier = userEntries(4800, 5000), 4800
	m := newModel(o)
	m.applyEarlier(earlierLoadedMsg{session: "ses_x", offset: 4600, full: true, entries: userEntries(0, 5000)})
	got := stripANSI(m.conversationBody())
	full := o
	full.History, full.HistoryEarlier = userEntries(0, 5000), 0
	whole := newModel(full)
	want := stripANSI(whole.conversationBody())
	if got != want {
		t.Fatal("body after loading differs from a full render")
	}
	if m.earlierAt != 0 {
		t.Fatal("row index kept")
	}
}

// S49-6: an older server sends everything: no row, nothing to load.
func TestResumeWithoutEarlier(t *testing.T) {
	o := plainOpts()
	o.History = userEntries(0, 10)
	m := newModel(o)
	if m.earlierAt != 0 || m.loadEarlier(true) != nil || strings.Contains(stripANSI(m.conversationBody()), "earlier messages") {
		t.Fatal("row without earlier entries")
	}
}

// S49-5: redraws of a saved agent transcript with no new entries render it
// once; a new width or new entries render again.
func TestAgentTranscriptRenderCached(t *testing.T) {
	v := &agentView{entries: userEntries(0, 300)}
	o, st := plainOpts(), newStyles(true)
	first := v.transcriptBody(&o, st, 80)
	for i := 0; i < 100; i++ {
		if v.transcriptBody(&o, st, 80) != first {
			t.Fatal("render changed")
		}
	}
	if v.renders != 1 {
		t.Fatalf("rendered %d times", v.renders)
	}
	v.transcriptBody(&o, st, 60)
	v.entries = userEntries(0, 301)
	v.transcriptBody(&o, st, 60)
	if v.renders != 3 {
		t.Fatalf("rendered %d times, want 3", v.renders)
	}
}
