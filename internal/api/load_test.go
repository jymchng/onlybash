package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

func get(srv *Server, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

// Card #290: more than the server can take is refused at once, and clearly;
// what tells a client that the daemon is there still answers.
func TestTooMuchLoadIsRefused(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	if err := mem.CreateAgent(ctx, &core.Agent{ID: "agt_1", Version: 1}); err != nil {
		t.Fatal(err)
	}
	refused := func(name string, rec *httptest.ResponseRecorder) {
		t.Helper()
		var out struct {
			Error struct {
				Code         string `json:"code"`
				RetryAfterMS int    `json:"retry_after_ms"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" || out.Error.Code != "overloaded" || out.Error.RetryAfterMS <= 0 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	srv.load.requests.Store(srv.load.maxRequests)
	srv.load.streams.Store(srv.load.maxStreams)
	refused("request", get(srv, "GET", "/v1/sessions", ""))
	refused("stream", get(srv, "GET", "/v1/events/stream", ""))
	for _, p := range []string{"/healthz", "/v1/runtime/info"} {
		if rec := get(srv, "GET", p, ""); rec.Code != 200 {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
	srv.load.requests.Store(0)
	srv.ActiveTasks = func() int { return int(srv.load.maxTurns) }
	refused("turn", get(srv, "POST", "/v1/agents/agt_1/tasks", `{"input":"x"}`))
	if tasks, _ := mem.ListTasks(ctx, store.TaskFilter{}); len(tasks) != 0 {
		t.Error("a refused prompt left a task")
	}
	srv.ActiveTasks = func() int { return 0 }
	if rec := get(srv, "POST", "/v1/agents/agt_1/tasks", `{"input":"x"}`); rec.Code != http.StatusAccepted {
		t.Errorf("after the load: %d %s", rec.Code, rec.Body)
	}
	if n := srv.load.requests.Load(); n != 0 {
		t.Errorf("%d requests still counted", n)
	}
}

// Every event of every run woke every terminal.
func TestNotificationsOfABurstGoTogether(t *testing.T) {
	t.Parallel()
	h := newNotificationHub()
	ch := h.subscribe()
	for i := range 1000 {
		h.publish(Notification{Type: "task.changed", TaskID: fmt.Sprintf("tsk_%d", i%3), State: "RUNNING", Seq: int64(i + 1)})
	}
	h.publish(Notification{Type: "task.changed", TaskID: "tsk_0", State: "COMPLETED"})
	var got []Notification
	batches := 0
	for len(got) == 0 || got[len(got)-1].State != "COMPLETED" {
		b := <-ch
		batches++
		got = append(got, b.notes...)
	}
	if batches > 20 || len(got) > 3*batches+1 {
		t.Errorf("%d notifications in %d wake-ups for a burst of 1001", len(got), batches)
	}
	last := map[string]int64{}
	for _, n := range got {
		if n.Seq != 0 && n.Seq <= last[n.TaskID] {
			t.Errorf("%s: %d after %d", n.TaskID, n.Seq, last[n.TaskID])
		}
		last[n.TaskID] = max(n.Seq, last[n.TaskID])
	}
	if last["tsk_0"] != 1000 || last["tsk_1"] != 998 || last["tsk_2"] != 999 {
		t.Errorf("the newest of each task: %v", last)
	}
}

// The state of a finished task is saved before its last event: a stream that
// looked in between ended without it, and the client took that for a lost
// connection.
func TestStreamEndsWithTheLastEvent(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	now := core.Now()
	task := &core.Task{ID: "tsk_end", State: core.TaskRunning, CreatedAt: now, Version: 1}
	if err := mem.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/v1/tasks/tsk_end/events/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	next := func() string {
		for sc.Scan() {
			if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				return d
			}
		}
		return ""
	}
	task.State, task.FinishedAt = core.TaskCompleted, &now
	if err := mem.UpdateTask(ctx, task, 1); err != nil {
		t.Fatal(err)
	}
	if err := mem.AppendEvent(ctx, &core.Event{TaskID: "tsk_end", Type: "usage"}); err != nil {
		t.Fatal(err)
	}
	if d := next(); !strings.Contains(d, `"usage"`) {
		t.Fatalf("first event %q", d)
	}
	time.Sleep(20 * time.Millisecond) // the stream sees that the task is over
	if err := mem.AppendEvent(ctx, &core.Event{TaskID: "tsk_end", Type: "task.completed"}); err != nil {
		t.Fatal(err)
	}
	if d := next(); !strings.Contains(d, `"task.completed"`) {
		t.Fatalf("the stream ended without the last event: %q", d)
	}
	if d := next(); d != "" {
		t.Fatalf("after the end: %q", d)
	}
}

// What a read of one session costs does not grow with its turns.
func TestSessionReadCost(t *testing.T) {
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	if err := mem.CreateSession(ctx, &core.Session{ID: "ses_1", Version: 1}); err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		if err := mem.CreateTask(ctx, &core.Task{ID: fmt.Sprintf("tsk_%d", i), SessionID: "ses_1", Metadata: map[string]string{"a": "b"}, CreatedAt: core.Now(),
			Execution: core.ExecutionConfig{PermissionMode: core.PermPlan}, Version: 1}); err != nil {
			t.Fatal(err)
		}
	}
	allocs := testing.AllocsPerRun(20, func() {
		if rec := get(srv, "GET", "/v1/sessions/ses_1", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"plan"`) {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	if allocs > 100 {
		t.Errorf("%.0f allocations to read a session of 200 turns", allocs)
	}
}

// Many clients at once lose nothing. CI runs this with the race detector.
func TestManyClientsAtOnce(t *testing.T) {
	t.Parallel()
	mem, err := store.OpenMemoryFileWithSessionLogs(filepath.Join(t.TempDir(), "state.json"), filepath.Join(t.TempDir(), "sessions"), 0)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Deps{Store: mem})
	ctx := context.Background()
	if err := mem.CreateAgent(ctx, &core.Agent{ID: "agt_1", Version: 1}); err != nil {
		t.Fatal(err)
	}
	const clients, each = 50, 5
	var wg sync.WaitGroup
	for c := range clients {
		wg.Go(func() {
			ch := srv.notes.subscribe()
			defer srv.notes.unsubscribe(ch)
			for i := range each {
				rec := get(srv, "POST", "/v1/agents/agt_1/sessions", `{}`)
				var sess core.Session
				if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil || rec.Code != http.StatusCreated {
					t.Errorf("create: %d %s", rec.Code, rec.Body)
					return
				}
				task := &core.Task{ID: fmt.Sprintf("tsk_%d_%d", c, i), SessionID: sess.ID, AgentID: "agt_1", State: core.TaskCompleted, Version: 1, CreatedAt: core.Now()}
				if err := mem.CreateTask(ctx, task); err != nil {
					t.Error(err)
				}
				go func() { _ = mem.AppendEvent(ctx, &core.Event{TaskID: task.ID, SessionID: sess.ID, Type: "note"}) }()
				if evs, err := mem.WaitEvents(ctx, task.ID, 0, 0); err != nil || len(evs) != 1 {
					t.Errorf("events %v, %v", evs, err)
				}
				for _, p := range []string{"/v1/sessions?limit=3&order=desc", "/v1/sessions/" + sess.ID, "/v1/tasks/" + task.ID + "/events", "/v1/tasks/" + task.ID + "/events/stream"} {
					if rec := get(srv, "GET", p, ""); rec.Code != 200 {
						t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
					}
				}
				if i == 0 {
					if _, err := mem.PurgeSession(ctx, sess.ID); err != nil {
						t.Error(err)
					}
				}
				if c == 0 {
					if err := mem.Save(); err != nil {
						t.Error(err)
					}
				}
			}
		})
	}
	wg.Wait()
	sessions, err := mem.ListSessions(ctx, store.SessionFilter{})
	if err != nil || len(sessions) != clients*(each-1) {
		t.Errorf("%d sessions, %v", len(sessions), err)
	}
	if n := srv.load.requests.Load() + srv.load.streams.Load(); n != 0 {
		t.Errorf("%d requests are still counted", n)
	}
}
