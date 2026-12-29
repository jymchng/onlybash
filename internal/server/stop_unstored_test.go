package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// noChanges is a store that does not take changes of tasks.
type noChanges struct {
	*store.Memory
	on atomic.Bool
}

func (s *noChanges) CompareAndSwapTask(ctx context.Context, t *core.Task, from core.TaskState, v int64) error {
	if s.on.Load() {
		return errors.New("the database is read-only")
	}
	return s.Memory.CompareAndSwapTask(ctx, t, from, v)
}

// Esc stops a turn also when the store does not take it, and the store has it
// as soon as it does (card #500).
func TestStopWhileTheStoreRefuses(t *testing.T) {
	st := &noChanges{Memory: store.NewMemory()}
	asked, ended := make(chan struct{}, 1), make(chan struct{}, 1)
	w := newHarnessWith(t, func(ctx context.Context, _ model.Request) (*model.Response, error) {
		asked <- struct{}{}
		<-ctx.Done()
		ended <- struct{}{}
		return nil, ctx.Err()
	}, Options{Store: st})
	id, err := w.submit("", "go", nil)
	if err != nil {
		t.Fatal(err)
	}
	<-asked
	st.on.Store(true)
	cancel := func(id string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/tasks/"+id+"/cancel", nil))
		return rec
	}
	rec := cancel(id)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatalf("the turn goes on: %d %s", rec.Code, rec.Body)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unsaved":"`) {
		t.Errorf("the answer: %d %s", rec.Code, rec.Body)
	}
	time.Sleep(200 * time.Millisecond) // the run ends, and cannot say so
	if tasks, _ := w.srv.Activity(); tasks == 0 {
		t.Error("the daemon counts as idle")
	}
	st.on.Store(false)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		k, err := st.GetTask(context.Background(), id)
		if err == nil && k.State == core.TaskCancelled {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("stored: %+v, %v", k, err)
		}
	}
}
