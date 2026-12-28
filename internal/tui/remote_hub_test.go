package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// A session on another host shows its host, and an unreachable host says so.
func TestHubShowsRemoteSessions(t *testing.T) {
	t.Parallel()
	m := agentModel()
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{
		{Current: true, SessionID: "ses_me", State: core.TaskCompleted},
		{SessionID: "box:ses_r", Title: "build", Host: "box", RemoteID: "ses_r", TaskID: "box:tsk_r", State: core.TaskRunning, Brief: "make release", SpawnedBy: "main"},
		{SessionID: "gpu:ses_g", Title: "train", Host: "gpu", RemoteID: "ses_g", State: core.TaskRunning, Brief: "epochs", Unreachable: true, Reason: "connection refused"},
		{SessionID: "ses_b", Title: "from-a", State: core.TaskCompleted, Brief: "lint", FromHost: "machine-a"},
	}})
	out := stripANSI(m.View())
	for _, want := range []string{"build @box  ↳ main · make release", "⚠ train @gpu  unreachable: connection refused · epochs", "from-a  ↳ from machine-a · lint"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if n, host := liveRemoteCount(m.overlay.sessions); n != 2 || host != "" {
		t.Fatalf("remote count %d %q", n, host)
	}
	if got := footerAgents(footerState{Agents: 3, Remote: 1, RemoteHost: "box"}); got != "← 3 agents · 1 on box" {
		t.Fatalf("footer: %q", got)
	}
	if got := footerAgents(footerState{Agents: 3, Remote: 2}); got != "← 3 agents · 2 remote" {
		t.Fatalf("footer: %q", got)
	}
	// Enter on a remote row names the attach command; it does not open a
	// local view of a session that is not here.
	m.overlay.sel = 1
	m = update(t, m, keyMsg("enter"))
	if m.overlay == nil || !strings.Contains(m.overlay.notice, "onlybash attach box:ses_r") {
		t.Fatalf("enter on remote row: %+v", m.overlay)
	}
}

func TestMirrorHubSession(t *testing.T) {
	t.Parallel()
	s := &core.Session{ID: "box:ses_r", Title: "build", Background: true, CreatedAt: time.Now(),
		Remote: &core.RemoteRef{Host: "box", SessionID: "ses_r", Status: "needs_input", LastTaskID: "tsk_r", LastTaskState: core.TaskRunning, LastBrief: "go"}}
	h := mirrorHubSession(s, "")
	if h.Host != "box" || h.TaskID != "box:tsk_r" || h.State != core.TaskWaitingApproval || h.group() != "needs" {
		t.Fatalf("mirror row: %+v", h)
	}
}

// The row's time is that of the last turn, not of the session (card #322).
func TestMirrorRowShowsTheLastTurnsTime(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-time.Hour)
	s := &core.Session{ID: "box:ses_r", CreatedAt: at.Add(-5 * time.Minute), Remote: &core.RemoteRef{Host: "box", SessionID: "ses_r",
		Status: "idle", LastTaskState: core.TaskCompleted, LastStarted: at, LastFinished: at.Add(36 * time.Second), UpdatedAt: time.Now()}}
	if h := mirrorHubSession(s, ""); h.Finished.Sub(h.Started) != 36*time.Second {
		t.Fatalf("row's time %s", h.Finished.Sub(h.Started))
	}
}

// The end of another session is drawn while nothing runs here, once.
func TestSessionNoticeWhileIdle(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/tasks/tsk_1/events" || r.URL.Query().Get("after_seq") != "6" {
			t.Errorf("asked %s", r.URL)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"events": []core.Event{{TaskID: "tsk_1", SessionID: "ses_me", Seq: 7, Type: "session.notice_delivered",
			Data: map[string]any{"name": "scout", "outcome": "completed", "summary": "PELICAN", "held": true}}}})
	}))
	defer srv.Close()
	m := agentModel()
	m.opts.Client, m.sessionID = client.New(srv.URL), "ses_me"
	n := client.Notification{Type: "session.notice", TaskID: "tsk_1", SessionID: "ses_me", Seq: 7}
	if other := n; true {
		other.SessionID = "ses_other"
		if m.handleNote(other) != nil {
			t.Fatal("asked for another session's notice")
		}
	}
	msg := m.handleNote(n)()
	m = update(t, m, msg)
	m = update(t, m, msg)
	out := stripANSI(strings.Join(m.history, ""))
	if strings.Count(out, `Session "scout" finished: completed · the agent will hear of it with your next message`) != 1 || !strings.Contains(out, "PELICAN") {
		t.Fatalf("history:\n%s", out)
	}
}

// /status shows the control socket of the session on screen (asked of the
// daemon: GET /v1/sessions/{id} → control_socket).
func TestStatusShowsControlSocket(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(core.Session{ID: "ses_me", ControlSocket: "uds:/home/u/.onlybash/run/ses_me.sock"})
	}))
	defer ts.Close()
	o := plainOpts()
	o.Client = client.New(ts.URL)
	m := newModel(o)
	m.width, m.height = 120, 40
	m.sessionID = "ses_me"
	if got := m.controlSocketLabel("ses_me"); got != "…" {
		t.Fatalf("before fetch: %q", got)
	}
	cmd := m.execCommand("/status")
	if cmd == nil {
		t.Fatal("no fetch")
	}
	batch, ok := cmd().(tea.BatchMsg) // the socket, and how often the server tries again
	if !ok {
		t.Fatal("one question only")
	}
	for _, ask := range batch {
		m = update(t, m, ask())
	}
	if out := stripANSI(m.renderInfoSheet(120)); !strings.Contains(out, "uds:/home/u/.onlybash/run/ses_me.sock") || !strings.Contains(out, "Control socket") {
		t.Fatalf("status sheet:\n%s", out)
	}
	m.sockets["ses_x"] = ""
	if got := m.controlSocketLabel("ses_x"); !strings.HasPrefix(got, "none") {
		t.Fatalf("no socket: %q", got)
	}
}
