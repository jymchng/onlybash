//go:build unix

package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// troubled is a database that refuses, or never answers, the changes of
// conversations.
type troubled struct {
	*store.Postgres
	how atomic.Value // "", "refuses", "slow" or "gone"
}

func (s *troubled) trouble(ctx context.Context, read bool) error {
	switch how, _ := s.how.Load().(string); {
	case how == "refuses" && !read:
		return errors.New("the database is read-only")
	case how == "slow" && !read, how == "gone":
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func (s *troubled) UpdateSession(ctx context.Context, sess *core.Session, v int64) error {
	if err := s.trouble(ctx, false); err != nil {
		return err
	}
	return s.Postgres.UpdateSession(ctx, sess, v)
}

func (s *troubled) GetSession(ctx context.Context, id string) (*core.Session, error) {
	if err := s.trouble(ctx, true); err != nil {
		return nil, err
	}
	return s.Postgres.GetSession(ctx, id)
}

func sendMode(srv *Server, m core.PermissionMode) *httptest.ResponseRecorder {
	r := httptest.NewRequest("PATCH", "/v1/sessions/"+crashSession, strings.NewReader(`{"permission_mode":"`+string(m)+`"}`))
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second) // as a terminal waits
	defer cancel()
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r.WithContext(ctx))
	return w
}

func runsIn(srv *Server) core.PermissionMode {
	return runPermissionMode(srv.executor, &core.Task{}, &core.Session{ID: crashSession})
}

// killed is a copy of a daemon's folder, as a kill leaves it.
func killed(t *testing.T, dir string) string {
	t.Helper()
	after := t.TempDir()
	if err := os.CopyFS(after, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	return after
}

// A mode made stricter while the store does not take it applies at once, the
// person hears that it is not stored, and a kill does not bring the looser one
// back (card #500).
func TestStricterModeOutlivesATroubledStore(t *testing.T) {
	for _, how := range []string{"refuses", "slow", "gone"} {
		t.Run("postgres "+how, func(t *testing.T) {
			dir, db := t.TempDir(), openPostgres(t)
			st := &troubled{Postgres: db}
			srv := crashServer(t, dir, answers(1), func(o *Options) { o.Store = st })
			crashSeed(t, srv)
			patchMode(t, srv, core.PermBypass)
			st.how.Store(how)
			began := time.Now()
			w := sendMode(srv, core.PermManual)
			if took := time.Since(began); took > 4500*time.Millisecond {
				t.Errorf("the answer took %s; a terminal waits 5 s", took)
			}
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"permission_mode":"manual"`) ||
				!strings.Contains(w.Body.String(), `"permission_mode_unsaved":"`) {
				t.Errorf("the person is not told: %d %s", w.Code, w.Body)
			}
			if got := runsIn(srv); got != core.PermManual {
				t.Errorf("the next call runs in %s", got)
			}
			next := crashServer(t, killed(t, dir), answers(1), func(o *Options) { o.Store = db })
			if got := runsIn(next); got != core.PermManual {
				t.Fatalf("after a kill it runs in %s", got)
			}
			waitStored(t, db, core.PermManual)
		})
	}
	t.Run("file", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("nothing is read-only for root")
		}
		dir := t.TempDir()
		srv := crashServer(t, dir, answers(1), nil)
		crashSeed(t, srv)
		patchMode(t, srv, core.PermBypass)
		if err := srv.Store.(*store.Memory).Save(); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"state.json", "state.json.journal"} {
			_ = os.Chmod(filepath.Join(dir, name), 0o400)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		w := sendMode(srv, core.PermManual)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"permission_mode_unsaved":"`) {
			t.Errorf("the person is not told: %d %s", w.Code, w.Body)
		}
		after := killed(t, dir)
		for _, name := range []string{"state.json", "state.json.journal"} {
			_ = os.Chmod(filepath.Join(after, name), 0o600)
		}
		next := crashServer(t, after, answers(1), nil)
		if got := runsIn(next); got != core.PermManual {
			t.Fatalf("after a kill it runs in %s", got)
		}
	})
}

func waitStored(t *testing.T, st store.Store, want core.PermissionMode) {
	t.Helper()
	var got core.PermissionMode
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if s, err := st.GetSession(context.Background(), crashSession); err == nil {
			if got = s.PermissionMode; got == want {
				return
			}
		}
	}
	t.Fatalf("stored is %q, want %q", got, want)
}

// The daemon tries again until the store takes the mode, without anybody
// choosing it again, and then keeps no note of it.
func TestUnstoredModeIsStoredLater(t *testing.T) {
	dir, db := t.TempDir(), openPostgres(t)
	st := &troubled{Postgres: db}
	srv := crashServer(t, dir, answers(1), func(o *Options) { o.Store = st })
	crashSeed(t, srv)
	patchMode(t, srv, core.PermBypass)
	st.how.Store("refuses")
	sendMode(srv, core.PermPlan)
	if tasks, _ := srv.Activity(); tasks == 0 {
		t.Error("a daemon with an unstored mode counts as idle")
	}
	st.how.Store("")
	waitStored(t, db, core.PermPlan)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		left, _ := os.ReadDir(filepath.Join(dir, "modes"))
		tasks, _ := srv.Activity()
		if len(left) == 0 && tasks == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("left over: %v, %d tasks", left, tasks)
		}
	}
}

// A mode chosen for a conversation of which nothing is stored yet is on disk
// when the answer comes.
func TestFirstModeKeptOverKill(t *testing.T) {
	dir := t.TempDir()
	srv := crashServer(t, dir, answers(1), nil)
	crashSeed(t, srv)
	crashTask(t, srv, "tsk_one", "hello")
	k, err := srv.Store.GetTask(context.Background(), "tsk_one")
	if err != nil {
		t.Fatal(err)
	}
	k.Execution.PermissionMode = core.PermAcceptEdits
	if err := srv.Store.UpdateTask(context.Background(), k, k.Version); err != nil {
		t.Fatal(err)
	}
	if err := srv.Store.(*store.Memory).Save(); err != nil {
		t.Fatal(err)
	}
	patchMode(t, srv, core.PermManual)
	if got := runsIn(crashServer(t, killed(t, dir), answers(1), nil)); got != core.PermManual {
		t.Fatalf("after a kill it runs in %s", got)
	}
}
