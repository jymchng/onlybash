package server

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// askedStore notes who asks PostgreSQL what.
type askedStore struct {
	*store.Postgres
	mu    sync.Mutex
	asked map[string]int
	total int
}

func (s *askedStore) note(what string) {
	pc := make([]uintptr, 24)
	frames := runtime.CallersFrames(pc[:runtime.Callers(3, pc)])
	var by []string
	for more := true; more && len(by) < 4; {
		var f runtime.Frame
		f, more = frames.Next()
		if name := f.Function; strings.Contains(name, "onlybash/internal/") {
			by = append(by, name[strings.LastIndex(name, "/")+1:]+fmt.Sprint(":", f.Line))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.total++
	s.asked[what+" < "+strings.Join(by, " < ")]++
}

func (s *askedStore) GetTask(ctx context.Context, id string) (*core.Task, error) {
	s.note("GetTask")
	return s.Postgres.GetTask(ctx, id)
}

func (s *askedStore) GetSession(ctx context.Context, id string) (*core.Session, error) {
	s.note("GetSession")
	return s.Postgres.GetSession(ctx, id)
}

func (s *askedStore) GetAgent(ctx context.Context, id string) (*core.Agent, error) {
	s.note("GetAgent")
	return s.Postgres.GetAgent(ctx, id)
}

func (s *askedStore) ListTasks(ctx context.Context, f store.TaskFilter) ([]*core.Task, error) {
	s.note("ListTasks")
	return s.Postgres.ListTasks(ctx, f)
}

func (s *askedStore) ListEvents(ctx context.Context, id string, after int64, limit int) ([]*core.Event, error) {
	s.note("ListEvents")
	return s.Postgres.ListEvents(ctx, id, after, limit)
}

func (s *askedStore) CreateTask(ctx context.Context, t *core.Task) error {
	s.note("CreateTask")
	return s.Postgres.CreateTask(ctx, t)
}

func (s *askedStore) CompareAndSwapTask(ctx context.Context, t *core.Task, state core.TaskState, version int64) error {
	s.note("CompareAndSwapTask")
	return s.Postgres.CompareAndSwapTask(ctx, t, state, version)
}

func (s *askedStore) UpdateTask(ctx context.Context, t *core.Task, version int64) error {
	s.note("UpdateTask")
	return s.Postgres.UpdateTask(ctx, t, version)
}

func (s *askedStore) UpdateSession(ctx context.Context, sess *core.Session, version int64) error {
	s.note("UpdateSession")
	return s.Postgres.UpdateSession(ctx, sess, version)
}

func (s *askedStore) PutCheckpoint(ctx context.Context, c *core.Checkpoint) error {
	s.note("PutCheckpoint")
	return s.Postgres.PutCheckpoint(ctx, c)
}

// Each question to PostgreSQL waits for a connection when hundreds of turns
// run, one after the other for one turn: their number is how long it takes to
// start (card #514). Unlike a time it is the same on every machine.
func TestTurnAsksTheStoreLittle(t *testing.T) {
	st := &askedStore{Postgres: openPostgres(t), asked: map[string]int{}}
	w := newHarnessWith(t, okProvider, Options{Store: st})
	sid := w.session(nil)
	turn := func(prompt string) {
		id := w.mustSubmit(sid, prompt, nil)
		w.srv.API.WaitForStarts()
		for !w.srv.executor.over(id) {
			time.Sleep(time.Millisecond)
		}
	}
	turn("first")
	st.mu.Lock()
	st.asked, st.total = map[string]int{}, 0
	st.mu.Unlock()
	const most = 11
	turn("second")
	st.mu.Lock()
	defer st.mu.Unlock()
	var all []string
	for what, n := range st.asked {
		all = append(all, fmt.Sprint(n, " ", what))
	}
	sort.Strings(all)
	t.Logf("%d questions:\n%s", st.total, strings.Join(all, "\n"))
	if st.total > most {
		t.Errorf("a turn asks the store %d times, at most %d were enough", st.total, most)
	}
}

func (e *Executor) over(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.inflight[id] == nil
}
