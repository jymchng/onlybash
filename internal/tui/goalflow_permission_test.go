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
			msg := m.startFlowCommand("/goal-max fix", "fix")().(flowStartedMsg)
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
	msg := m.startFlowCommand("/goal-max fix", "fix")().(flowStartedMsg)
	if msg.err == nil || !strings.Contains(msg.err.Error(), "set goal-max permission mode") {
		t.Fatalf("%v", msg.err)
	}
	m = update(t, m, m.pushPermission()())
	if !strings.Contains(m.View(), "Could not change the permission mode.") {
		t.Fatal(m.View())
	}
}

func TestShiftTabCyclesPermissionWithInfoSheetOpen(t *testing.T) {
	for _, tab := range []string{"Goals", "Status"} {
		t.Run(tab, func(t *testing.T) {
			var patched string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPatch {
					http.NotFound(w, r)
					return
				}
				var body map[string]string
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				patched = body["permission_mode"]
				w.WriteHeader(http.StatusNoContent)
			}))
			defer srv.Close()
			m := flowModel(core.WorkflowRunning)
			m.sessionID = "ses_1"
			m.opts.Client = client.New(srv.URL)
			m.opts.Permission = core.PermAuto
			m.openInfo(tab)
			mm, cmd := m.Update(keyMsg("shift+tab"))
			m = mm.(model)
			if cmd == nil {
				t.Fatal("shift+tab did not push a permission change")
			}
			if msg := cmd(); msg != nil {
				if p, ok := msg.(permissionPushedMsg); !ok || p.err != nil {
					t.Fatalf("permission update: %+v", msg)
				}
			}
			if m.opts.Permission != core.PermManual {
				t.Fatalf("mode = %q, want manual", m.opts.Permission)
			}
			if patched != string(core.PermManual) {
				t.Fatalf("PATCH permission_mode = %q, want manual", patched)
			}
			if m.info == nil {
				t.Fatalf("%s sheet closed on shift+tab", tab)
			}
		})
	}
}
