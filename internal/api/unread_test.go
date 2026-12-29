package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #506: kill -9 of onlybash -p left its turn running in the daemon, with
// its subagents, for nobody.
func TestTurnOfAKilledClientEnds(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		meta    map[string]string
		back    bool // the client connects again
		stopped int32
	}{
		{"killed", map[string]string{core.MetaEndUnread: "true"}, false, 2},
		{"lost its connection", map[string]string{core.MetaEndUnread: "true"}, true, 0},
		{"of a terminal", nil, false, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			srv, mem := newTestAPI(t)
			srv.unread.wait = 300 * time.Millisecond
			var stopped atomic.Int32
			srv.CancelTask = func(string) { stopped.Add(1) }
			h := srv.Handler()
			agent := createTestAgent(t, h, "unread")
			ctx := context.Background()
			for id, parent := range map[string]string{"tsk_main": "", "tsk_sub": "tsk_main"} {
				if err := mem.CreateTask(ctx, &core.Task{ID: id, ParentTaskID: parent, AgentID: agent.ID, State: core.TaskRunning, Input: "x", Metadata: c.meta, CreatedAt: core.Now(), Version: 1}); err != nil {
					t.Fatal(err)
				}
			}
			hs := httptest.NewServer(h)
			defer hs.Close()
			follow := func() (leave func()) {
				ctx, cancel := context.WithCancel(ctx)
				req, err := http.NewRequestWithContext(ctx, "GET", hs.URL+"/v1/tasks/tsk_main/events/stream", nil)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				return func() { cancel(); _ = resp.Body.Close() }
			}
			follow()()
			if c.back {
				defer follow()()
			}
			for end := time.Now().Add(10 * time.Second); c.stopped > 0 && stopped.Load() < c.stopped && time.Now().Before(end); {
				time.Sleep(10 * time.Millisecond)
			}
			if c.stopped == 0 {
				time.Sleep(time.Second)
			}
			if n := stopped.Load(); n != c.stopped {
				t.Errorf("%d tasks were stopped, want %d", n, c.stopped)
			}
			if task, err := mem.GetTask(ctx, "tsk_main"); err != nil || (task.State == core.TaskCancelled) != (c.stopped > 0) {
				t.Errorf("%+v %v", task, err)
			}
		})
	}
}
