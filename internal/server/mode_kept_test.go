//go:build unix

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// modeStore opens the same store again and again, as a daemon that restarts.
func modeStore(t *testing.T, kind string) func() *Server {
	dir := t.TempDir()
	var change func(*Options)
	if kind == "postgres" {
		st := openPostgres(t)
		change = func(o *Options) { o.Store = st }
	}
	return func() *Server {
		t.Helper()
		srv := crashServer(t, dir, answers(20), change)
		crashSeed(t, srv)
		return srv
	}
}

func patchMode(t *testing.T, srv *Server, m core.PermissionMode) {
	t.Helper()
	r := httptest.NewRequest("PATCH", "/v1/sessions/"+crashSession, strings.NewReader(`{"permission_mode":"`+string(m)+`"}`))
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", w.Code, w.Body)
	}
}

func shownMode(t *testing.T, srv *Server) core.PermissionMode {
	t.Helper()
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/v1/sessions/"+crashSession, nil))
	var s core.Session
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s.PermissionMode
}

// wantMode checks what the API says and what a turn that names no mode runs with.
func wantMode(t *testing.T, srv *Server, want core.PermissionMode) {
	t.Helper()
	runs := runPermissionMode(srv.executor, &core.Task{}, &core.Session{ID: crashSession})
	if got := shownMode(t, srv); got != want || runs != want {
		t.Fatalf("the session shows %q and runs %q, want %q", got, runs, want)
	}
}

// Card #262: a session's permission mode is the same after a restart.
func TestSessionModeKeptOverRestart(t *testing.T) {
	for _, kind := range []string{"file", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			open := modeStore(t, kind)
			srv := open()
			turn := func(id string) {
				t.Helper()
				crashTask(t, srv, id, "hello") // in bypassPermissions
				if err := srv.executor.Run(context.Background(), id); err != nil {
					t.Fatal(err)
				}
				waitTask(t, srv, id)
			}
			turn(core.NewID(core.PrefixTask))
			wantMode(t, srv, core.PermBypass)
			for _, m := range []core.PermissionMode{core.PermAcceptEdits, core.PermPlan, core.PermManual, core.PermAuto, core.PermDontAsk, core.PermBypass} {
				patchMode(t, srv, m)
				_ = srv.Close()
				srv = open()
				wantMode(t, srv, m)
			}
			// A turn's own mode is the session's from then on.
			patchMode(t, srv, core.PermPlan)
			turn(core.NewID(core.PrefixTask))
			_ = srv.Close()
			srv = open()
			wantMode(t, srv, core.PermBypass)
		})
	}
}

// A daemon that is killed right after the mode was narrowed has stored it.
func TestSessionModeKeptOverKill(t *testing.T) {
	dir := t.TempDir()
	srv := crashServer(t, dir, answers(1), nil)
	crashSeed(t, srv)
	patchMode(t, srv, core.PermBypass)
	patchMode(t, srv, core.PermManual)
	data, err := os.ReadFile(filepath.Join(dir, "state.json")) // no Close: what a kill leaves
	if err != nil {
		t.Fatal(err)
	}
	after := t.TempDir()
	if err := os.WriteFile(filepath.Join(after, "state.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	wantMode(t, crashServer(t, after, answers(1), nil), core.PermManual)
}

// A turn taken up again after a crash runs in the session's mode, not in the
// one it was sent with.
func TestTurnTakenUpKeepsNarrowedMode(t *testing.T) {
	open := modeStore(t, "postgres") // the state file ends such a turn at the start
	srv := open()
	crashTask(t, srv, "tsk_cut", "hello")
	ctx := context.Background()
	k, err := srv.Store.GetTask(ctx, "tsk_cut")
	if err != nil {
		t.Fatal(err)
	}
	k.State = core.TaskRunning
	if err := srv.Store.UpdateTask(ctx, k, k.Version); err != nil {
		t.Fatal(err)
	}
	patchMode(t, srv, core.PermAcceptEdits)
	_ = srv.Close()
	srv = open()
	if err := srv.executor.Run(ctx, "tsk_cut"); err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, "tsk_cut")
	wantMode(t, srv, core.PermAcceptEdits)
}

// A message from another session starts a turn in the mode the session has
// now, not in the one its last turn was sent with.
func TestMessageTurnKeepsMode(t *testing.T) {
	p := answers(3)
	srv := crashServer(t, t.TempDir(), p, nil)
	crashSeed(t, srv)
	crashTurn(t, srv, p, "tsk_one")
	patchMode(t, srv, core.PermAcceptEdits)
	last, err := srv.Store.GetTask(context.Background(), "tsk_one")
	if err != nil {
		t.Fatal(err)
	}
	r := &recipient{agentID: "agt_test", last: last}
	r.SessionID = crashSession
	id, err := srv.executor.startMessageTurn(context.Background(), r, "hello", "ses_other")
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, id)
	wantMode(t, srv, core.PermAcceptEdits)
}

// What an older version stored: no mode, or one it did not keep up to date.
func TestSessionModeFromOlderVersion(t *testing.T) {
	for _, c := range []struct {
		name               string
		stored, last, want core.PermissionMode
	}{
		{"last run", "", core.PermAcceptEdits, core.PermAcceptEdits},
		{"last run in bypass may have been narrowed since", "", core.PermBypass, core.PermManual},
		{"no run", "", "", ""},
		{"narrower run after a step back", core.PermBypass, core.PermPlan, core.PermPlan},
		{"wider run after a step back", core.PermPlan, core.PermBypass, core.PermPlan},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := crashServer(t, t.TempDir(), answers(1), nil)
			crashSeed(t, srv)
			ctx := context.Background()
			s, err := srv.Store.GetSession(ctx, crashSession)
			if err != nil {
				t.Fatal(err)
			}
			s.PermissionMode = c.stored
			if err := srv.Store.UpdateSession(ctx, s, s.Version); err != nil {
				t.Fatal(err)
			}
			if c.last != "" {
				k := &core.Task{ID: "tsk_old", AgentID: "agt_test", SessionID: crashSession, State: core.TaskCompleted, CreatedAt: core.Now(), Version: 1}
				k.Execution.PermissionMode = c.last
				if err := srv.Store.CreateTask(ctx, k); err != nil {
					t.Fatal(err)
				}
			}
			if got, _ := srv.modes.Get(crashSession); got != c.want {
				t.Fatalf("mode %q, want %q", got, c.want)
			}
		})
	}
}
