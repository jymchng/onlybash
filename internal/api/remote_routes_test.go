package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func TestRuntimeInfoReportsCapabilities(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	rec := doReq(t, srv.Handler(), "GET", "/v1/runtime/info", nil, nil)
	var info struct {
		APIVersion   int      `json:"api_version"`
		Capabilities []string `json:"capabilities"`
		MachineID    string   `json:"machine_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.APIVersion != APIVersion || len(info.Capabilities) == 0 || info.Capabilities[0] != "sessions" {
		t.Fatalf("info: %s", rec.Body.String())
	}
}

// One stream can follow several sessions (session_id=a,b), as a remote
// host's follower does.
func TestNotificationsStreamSessionList(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/v1/events/stream?session_id=ses_a,ses_b", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got := make(chan Notification, 8)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if line := sc.Text(); len(line) > 6 && line[:6] == "data: " {
				var n Notification
				if json.Unmarshal([]byte(line[6:]), &n) == nil {
					got <- n
				}
			}
		}
	}()
	time.Sleep(30 * time.Millisecond)
	for _, id := range []string{"ses_c", "ses_b", "ses_a"} {
		srv.PublishNotification(Notification{Type: "session.changed", SessionID: id})
	}
	var seen []string
	for len(seen) < 2 {
		select {
		case n := <-got:
			seen = append(seen, n.SessionID)
		case <-time.After(2 * time.Second):
			t.Fatalf("got %v", seen)
		}
	}
	if seen[0] != "ses_b" || seen[1] != "ses_a" {
		t.Fatalf("got %v, want ses_b, ses_a (ses_c filtered)", seen)
	}
}

func TestGetSessionReportsControlSocket(t *testing.T) {
	t.Parallel()
	srv, st := newTestAPI(t)
	now := core.Now()
	if err := st.CreateSession(context.Background(), &core.Session{ID: "ses_sock", AgentID: "agt", Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now, Version: 1}); err != nil {
		t.Fatal(err)
	}
	srv.SetControlSocket(func(id string) (string, error) {
		if id == "ses_none" {
			return "", errors.New("mkdir /run/user/0/onlybash: permission denied")
		}
		return "uds:/run/" + id + ".sock", nil
	})
	rec := doReq(t, srv.Handler(), "GET", "/v1/sessions/ses_sock", nil, nil)
	var s core.Session
	_ = json.Unmarshal(rec.Body.Bytes(), &s)
	if s.ControlSocket != "uds:/run/ses_sock.sock" {
		t.Fatalf("control_socket: %s", rec.Body.String())
	}
	if err := st.CreateSession(context.Background(), &core.Session{ID: "ses_none", AgentID: "agt", Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now, Version: 1}); err != nil {
		t.Fatal(err)
	}
	rec = doReq(t, srv.Handler(), "GET", "/v1/sessions/ses_none", nil, nil)
	if !strings.Contains(rec.Body.String(), `"control_socket_error":"mkdir /run/user/0/onlybash: permission denied"`) {
		t.Fatalf("control_socket_error: %s", rec.Body.String())
	}
}
