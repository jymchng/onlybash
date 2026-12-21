package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func TestFlowStartPersistsPermissionBeforeWorkflow(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "new session", true: "existing session"}[existing], func(t *testing.T) {
			var calls []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.Method+" "+r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == "PATCH":
					var body map[string]string
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					if body["permission_mode"] != string(core.PermBypass) {
						t.Errorf("mode %v", body)
					}
					w.WriteHeader(http.StatusNoContent)
				case strings.HasSuffix(r.URL.Path, "/workflows"):
					_, _ = w.Write([]byte(`{"workflow_run_id":"wfr_1","state":"RUNNING"}`))
				default:
					_, _ = w.Write([]byte(`{"session_id":"ses_1"}`))
				}
			}))
			defer srv.Close()
			m := newModel(plainOpts())
			m.opts.Client = client.New(srv.URL)
			m.opts.AgentID = "agt_1"
			m.opts.Permission = core.PermBypass
			if existing {
				m.sessionID = "ses_1"
			}
			msg := m.startFlowCommand("/goal-flow fix", "fix")().(flowStartedMsg)
			if msg.err != nil {
				t.Fatal(msg.err)
			}
			n := len(calls)
			if n < 2 || calls[n-2] != "PATCH /v1/sessions/ses_1" || calls[n-1] != "POST /v1/sessions/ses_1/workflows" {
				t.Fatalf("order %v", calls)
			}
		})
	}
}

func TestFlowPermissionFailureIsVisible(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"code":"forbidden","message":"mode rejected"}}`, http.StatusForbidden)
	}))
	defer srv.Close()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.sessionID = "ses_1"
	m.opts.Client = client.New(srv.URL)
	m.opts.Permission = core.PermBypass
	msg := m.startFlowCommand("/goal-flow fix", "fix")().(flowStartedMsg)
	if msg.err == nil || !strings.Contains(msg.err.Error(), "set goal-flow permission mode") {
		t.Fatalf("%v", msg.err)
	}
	m = update(t, m, m.pushPermission()())
	if !strings.Contains(m.View(), "could not change permission mode") {
		t.Fatal(m.View())
	}
}
