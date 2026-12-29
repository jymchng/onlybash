package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// creating is a store whose next new tasks go wrong.
type creating struct {
	*store.Memory
	fails atomic.Int32 // that many are refused
	late  atomic.Bool  // the task is made, and the answer lost
}

func (s *creating) CreateTask(ctx context.Context, t *core.Task) error {
	if s.fails.Add(-1) >= 0 {
		return errors.New("the database is read-only")
	}
	err := s.Memory.CreateTask(ctx, t)
	if s.late.CompareAndSwap(true, false) {
		return context.DeadlineExceeded
	}
	return err
}

func postKeyed(ctx context.Context, w *wakeHarness, key, session, meta string) (id string, rec *httptest.ResponseRecorder) {
	if meta == "" {
		meta = "{}"
	}
	r := httptest.NewRequest("POST", "/v1/agents/"+w.agent.ID+"/tasks", strings.NewReader(`{"input":"go","session_id":"`+session+`","metadata":`+meta+`}`))
	r.Header.Set("Idempotency-Key", key)
	rec = httptest.NewRecorder()
	w.h.ServeHTTP(rec, r.WithContext(ctx))
	var ref struct {
		TaskID string `json:"task_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &ref)
	return ref.TaskID, rec
}

// A request to start a turn that is sent again with its key is carried out
// once, whatever happened to the first (card #500).
func TestStartIsCarriedOutOnce(t *testing.T) {
	ctx := context.Background()
	open := func(t *testing.T) (*wakeHarness, *creating) {
		st := &creating{Memory: store.NewMemory()}
		return newHarnessWith(t, okProvider, Options{Store: st}), st
	}
	one := func(t *testing.T, w *wakeHarness, id string) {
		t.Helper()
		if id == "" {
			t.Fatal("no task")
		}
		if k := waitTask(t, w.srv, id); k.State != core.TaskCompleted {
			t.Errorf("the turn is %s", k.State)
		}
		if all, _ := w.srv.Store.ListTasks(ctx, store.TaskFilter{}); len(all) != 1 {
			t.Errorf("%d turns", len(all))
		}
	}
	t.Run("the store refused it", func(t *testing.T) {
		w, st := open(t)
		st.fails.Store(1)
		if _, rec := postKeyed(ctx, w, "k", "", ""); rec.Code < 500 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		id, rec := postKeyed(ctx, w, "k", "", "")
		if rec.Code != http.StatusAccepted {
			t.Fatalf("sent again: %d %s", rec.Code, rec.Body)
		}
		one(t, w, id)
	})
	t.Run("the store's answer was lost", func(t *testing.T) {
		w, st := open(t)
		st.late.Store(true)
		_, rec := postKeyed(ctx, w, "k", "", "")
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "retry_after_ms") {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
		id, _ := postKeyed(ctx, w, "k", "", "")
		one(t, w, id)
	})
	t.Run("the answer was lost, and there is no key", func(t *testing.T) {
		w, st := open(t)
		st.late.Store(true)
		// A client repeats what is refused as "overloaded": a second turn.
		if _, rec := postKeyed(ctx, w, "", "", ""); rec.Code < 400 || strings.Contains(rec.Body.String(), "overloaded") {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("the client named the conversation", func(t *testing.T) {
		w, _ := open(t)
		const session = "0b1c2d3e-4f50-4a6b-8c7d-9e0f1a2b3c4d"
		first, _ := postKeyed(ctx, w, "k", session, `{"new_session_id":"true"}`)
		waitTask(t, w.srv, first)
		again, rec := postKeyed(ctx, w, "k", session, `{"new_session_id":"true"}`)
		if again != first {
			t.Fatalf("sent again: %d %s", rec.Code, rec.Body)
		}
		one(t, w, first)
	})
	t.Run("many at once", func(t *testing.T) {
		w, _ := open(t)
		var wg sync.WaitGroup
		ids := make([]string, 20)
		for i := range ids {
			wg.Go(func() { ids[i], _ = postKeyed(ctx, w, "k", "", "") })
		}
		wg.Wait()
		for _, id := range ids {
			if id != ids[0] {
				t.Fatalf("%v", ids)
			}
		}
		one(t, w, ids[0])
	})
	t.Run("the client went away before", func(t *testing.T) {
		w, _ := open(t)
		gone, cancel := context.WithCancel(ctx)
		cancel()
		postKeyed(gone, w, "k", "", "")
		if all, _ := w.srv.Store.ListTasks(ctx, store.TaskFilter{}); len(all) != 0 {
			t.Fatalf("%d turns", len(all))
		}
		id, _ := postKeyed(ctx, w, "k", "", "")
		one(t, w, id)
	})
}
