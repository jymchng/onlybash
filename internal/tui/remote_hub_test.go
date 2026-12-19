package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
	m = update(t, m, cmd())
	if out := stripANSI(m.renderInfoSheet(120)); !strings.Contains(out, "uds:/home/u/.onlybash/run/ses_me.sock") || !strings.Contains(out, "Control socket") {
		t.Fatalf("status sheet:\n%s", out)
	}
	m.sockets["ses_x"] = ""
	if got := m.controlSocketLabel("ses_x"); !strings.HasPrefix(got, "none") {
		t.Fatalf("no socket: %q", got)
	}
}
