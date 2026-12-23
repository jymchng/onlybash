package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
)

// watch opens a terminal's stream and returns the counts it is told.
func watch(t *testing.T, url, terminal, session string) (<-chan int, func()) {
	t.Helper()
	s, err := client.New(url).AsTerminal(terminal).StreamNotifications(context.Background(), map[string]string{"terminal": terminal, "viewing": session})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	out := make(chan int, 16)
	go func() {
		for n := range s.Notifications {
			if n.Type == "session.viewers" && n.SessionID == session {
				out <- n.Others
			}
		}
	}()
	return out, s.Close
}

func told(t *testing.T, ch <-chan int, want int) {
	t.Helper()
	select {
	case n := <-ch:
		if n != want {
			t.Fatalf("told %d others, want %d", n, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("not told of %d others", want)
	}
}

func quietCount(t *testing.T, ch <-chan int) {
	t.Helper()
	select {
	case n := <-ch:
		t.Fatalf("told %d for no reason", n)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestViewersOfASession(t *testing.T) {
	ts := httptest.NewServer(newServer(Deps{}).Handler())
	t.Cleanup(ts.Close) // after the streams' own cleanup: it waits for them
	a, _ := watch(t, ts.URL, "a", "ses_1")
	told(t, a, 0)
	b, closeB := watch(t, ts.URL, "b", "ses_1")
	told(t, a, 1)
	told(t, b, 1)
	// Another session, and a terminal that opens its stream anew, change
	// nothing.
	other, _ := watch(t, ts.URL, "c", "ses_2")
	told(t, other, 0)
	b2, closeB2 := watch(t, ts.URL, "b", "ses_1")
	told(t, b2, 1)
	closeB()
	quietCount(t, a)
	closeB2() // quit or killed: the connection closes
	told(t, a, 0)
}

// A terminal whose connection died unnoticed stops counting, and counts
// again when it is heard of.
func TestSilentViewerExpires(t *testing.T) {
	oldPing, oldTTL := ssePingInterval, viewerTTL
	ssePingInterval, viewerTTL = 10*time.Millisecond, 400*time.Millisecond
	ts := httptest.NewServer(newServer(Deps{}).Handler())
	t.Cleanup(func() { ts.Close(); ssePingInterval, viewerTTL = oldPing, oldTTL })
	stop := make(chan struct{})
	defer close(stop)
	alive := func(id string) {
		req, _ := http.NewRequest("GET", ts.URL+"/v1/nothing", nil)
		req.Header.Set(TerminalHeader, id)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}
	a, _ := watch(t, ts.URL, "a", "ses_1")
	told(t, a, 0)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
				alive("a")
			}
		}
	}()
	b, _ := watch(t, ts.URL, "b", "ses_1")
	told(t, a, 1)
	told(t, b, 1)
	told(t, a, 0) // b asks for nothing any more
	alive("b")
	told(t, a, 1)
}
