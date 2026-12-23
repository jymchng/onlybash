package tui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/client"
)

func viewersNote(session string, n int) notifyEventMsg {
	return notifyEventMsg{note: client.Notification{Type: "session.viewers", SessionID: session, Others: n}}
}

func TestOpenInAnotherTerminalNotice(t *testing.T) {
	step := func(m model, msg tea.Msg) model {
		next, _ := m.Update(msg)
		return next.(model)
	}
	m := newModel(Options{SessionID: "ses_1", Plain: true})
	m = step(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	const full = "This conversation is open in another terminal too; the two can't see each other's work"
	m = step(m, viewersNote("ses_2", 1)) // of a session shown before
	if strings.Contains(m.View(), "open in") {
		t.Fatal(m.View())
	}
	m = step(m, viewersNote("ses_1", 1))
	if strings.Count(m.View(), full) != 1 {
		t.Fatal(m.View())
	}
	m = step(m, viewersNote("ses_1", 2))
	if !strings.Contains(m.View(), "open in 2 other terminals too; they can't") {
		t.Fatal(m.View())
	}

	// A terminal that reconnects is not reported as gone.
	m = step(m, viewersNote("ses_1", 0))
	stale := viewersGoneMsg{gen: m.othersGen}
	m = step(m, viewersNote("ses_1", 1))
	m = step(m, stale)
	if !strings.Contains(m.View(), full) {
		t.Fatal(m.View())
	}
	m = step(m, viewersNote("ses_1", 0))
	m = step(m, viewersGoneMsg{gen: m.othersGen})
	if v := m.View(); strings.Contains(v, " too") || !strings.Contains(v, "No longer open in another terminal") {
		t.Fatal(v)
	}

	// Narrow terminals: one line that fits, on a screen that still fits.
	m = step(m, viewersNote("ses_1", 1))
	for _, w := range []int{60, 40, 20} {
		m = step(m, tea.WindowSizeMsg{Width: w, Height: 14})
		rows := strings.Split(strings.TrimRight(m.View(), "\n"), "\n")
		found := 0
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r), "open in another") {
				found++
				if lipgloss.Width(r) > w {
					t.Fatalf("width %d: %q", w, r)
				}
			}
		}
		if found != 1 || len(rows) > 14 {
			t.Fatalf("width %d: %d notices, %d rows\n%s", w, found, len(rows), m.View())
		}
	}
}

// The stream names the terminal and the conversation, and is opened anew when
// another conversation is on screen.
func TestStreamFollowsTheConversation(t *testing.T) {
	asked := make(chan string, 4)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/tasks" {
			asked <- r.Header.Get("X-OnlyBash-Terminal") + " asks"
		}
		if r.URL.Path != "/v1/events/stream" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		asked <- q.Get("terminal") + " " + q.Get("viewing")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer ts.Close()
	defer ts.CloseClientConnections()
	m := newModel(Options{SessionID: "ses_1", Plain: true, Client: client.New(ts.URL)})
	open := func(cmd tea.Cmd) {
		t.Helper()
		next, _ := m.Update(cmd())
		m = next.(model)
	}
	want := func(s string) {
		t.Helper()
		select {
		case got := <-asked:
			if got != s {
				t.Fatalf("%q, want %q", got, s)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no stream")
		}
	}
	open(m.openNotes())
	want(m.clientID + " ses_1")
	m.checkInbox()() // what an idle terminal asks for every 30 s
	want(m.clientID + " asks")
	first := m.notes
	m.others = 1
	m.sessionID = "ses_2" // /resume
	open(m.followShown())
	want(m.clientID + " ses_2")
	if m.others != 0 || m.notes == first || m.followShown() != nil {
		t.Fatalf("others %d", m.others)
	}
	select {
	case <-first.Done:
	case <-time.After(5 * time.Second):
		t.Fatal("the old stream stays open")
	}
	// Its end does not touch the new one.
	now := m.notes
	next, _ := m.Update(notifyEndMsg{stream: first})
	if m = next.(model); m.notes != now {
		t.Fatal("the new stream was dropped")
	}
	m.sessionID = "" // /rewind to the first prompt
	open(m.followShown())
	want(" ")
	m.notes.Close()
}
