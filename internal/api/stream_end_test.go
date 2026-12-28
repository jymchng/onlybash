package api

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// goneStore answers the first look at the events and then finds the client
// gone, as when a terminal closes at the end of a turn.
type goneStore struct {
	*store.Memory
	gone context.CancelFunc
}

func (s *goneStore) ListEvents(ctx context.Context, id string, after int64, limit int) ([]*core.Event, error) {
	s.gone()
	return s.Memory.ListEvents(ctx, id, after, limit)
}

// A stream whose client goes while the last events are on their way ends. It
// went round and round without a pause, and used a whole processor for each
// such client until the daemon was stopped.
func TestStreamEndsWithItsClient(t *testing.T) {
	mem := store.NewMemory()
	seedEvents(t, mem, "tsk_end", core.TaskRunning, 3)
	ctx, cancel := context.WithCancel(t.Context())
	srv := New(Deps{Store: &goneStore{mem, cancel}})
	now := core.Now()
	task := &core.Task{ID: "tsk_end", State: core.TaskCompleted, FinishedAt: &now}
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.streamEnd(ctx, newSSEWriter(rec), rec, task, 0)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream goes on without its client")
	}
}
