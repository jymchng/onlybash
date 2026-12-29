package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// modeServer keeps one session's permission mode.
type modeServer struct {
	mu      sync.Mutex
	mode    core.PermissionMode
	patched []string
}

func modeModel(t *testing.T, mode core.PermissionMode) (model, *modeServer) {
	t.Helper()
	s := &modeServer{mode: mode}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.Method == http.MethodPatch {
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			s.mode = core.PermissionMode(in["permission_mode"])
			s.patched = append(s.patched, in["permission_mode"])
		}
		_ = json.NewEncoder(w).Encode(core.Session{ID: "ses_1", PermissionMode: s.mode})
	}))
	t.Cleanup(srv.Close)
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.sessionID, m.opts.Client, m.opts.AllowBypass, m.opts.Permission = "ses_1", client.New(srv.URL), true, core.PermBypass
	return m, s
}

// The footer follows a mode another terminal, or a turn, gave the session.
func TestFooterFollowsSessionMode(t *testing.T) {
	m, _ := modeModel(t, core.PermAcceptEdits)
	_ = m.handleNote(client.Notification{Type: "session.changed", SessionID: "ses_1"})
	if !m.notePerm {
		t.Fatal("the change was not noted")
	}
	answer := m.refreshPermission()()
	m = update(t, m, answer)
	if m.opts.Permission != core.PermAcceptEdits {
		t.Fatalf("footer %q, want acceptEdits", m.opts.Permission)
	}
	// An answer from before a change made here does not undo it.
	stale := m.refreshPermission()()
	m.opts.Permission = core.PermPlan
	push := m.pushPermission()
	m = update(t, m, stale)
	m = update(t, m, push())
	m = update(t, m, stale)
	if m.opts.Permission != core.PermPlan {
		t.Fatalf("footer %q, want plan", m.opts.Permission)
	}
}

// Quick presses of shift+tab reach the server in order, the last one last.
func TestModeChangesAreSentInOrder(t *testing.T) {
	m, s := modeModel(t, core.PermBypass)
	first := m.cyclePermission()
	for range 3 {
		if cmd := m.cyclePermission(); cmd != nil {
			t.Fatal("a second change is on its way beside the first")
		}
	}
	mm, next := m.Update(first())
	if next == nil {
		t.Fatal("the last change was not sent")
	}
	m = update(t, mm.(model), next())
	if want := []string{"auto", "plan"}; !slices.Equal(s.patched, want) || m.opts.Permission != core.PermPlan || len(m.permOut) != 0 {
		t.Fatalf("sent %v, footer %q, want %v", s.patched, m.opts.Permission, want)
	}
}

// A change the server did not take is not shown as if it applied.
func TestFailedModeChangeIsTakenBack(t *testing.T) {
	m, _ := modeModel(t, core.PermPlan)
	gone := httptest.NewServer(nil)
	gone.Close()
	m.opts.Client, m.opts.Permission = client.New(gone.URL), core.PermPlan
	first := m.cyclePermission()
	_ = m.cyclePermission()
	mm, next := m.Update(first())
	m = update(t, mm.(model), next())
	if m.opts.Permission != core.PermPlan {
		t.Fatalf("footer %q, want plan", m.opts.Permission)
	}
}

// /resume: the conversation continues in this terminal's mode, or in its own
// when that allows less.
func TestResumeCommandMode(t *testing.T) {
	for _, c := range []struct{ here, there, want core.PermissionMode }{
		{core.PermBypass, core.PermPlan, core.PermPlan},
		{core.PermBypass, core.PermAcceptEdits, core.PermAcceptEdits},
		{core.PermManual, core.PermBypass, core.PermManual},
		{core.PermAuto, "", core.PermAuto},
	} {
		m, _ := modeModel(t, c.there)
		m.sessionID, m.opts.Permission = "ses_0", c.here
		m = update(t, m, resumedMsg{command: "/resume", id: "ses_1", mode: c.there})
		if m.opts.Permission != c.want || len(m.permOut) != 1 || m.permOut[0] != (permissionPush{sessionID: "ses_1", mode: c.want}) {
			t.Errorf("%s here, %s there: %s, sent %v; want %s", c.here, c.there, m.opts.Permission, m.permOut, c.want)
		}
	}
}
