package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// TestDeleteSessionPurges: DELETE /v1/sessions/{id} cancels the running
// turn and removes the session, its tasks (subagents too), their events and
// the session folder; a second DELETE is a 404.
func TestDeleteSessionPurges(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	var cancelled []string
	srv.CancelTask = func(id string) { cancelled = append(cancelled, id) }
	h := srv.Handler()
	agent := createTestAgent(t, h, "deleter")

	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil)
	var sess core.Session
	decodeBody(t, rec, &sess)
	rec = doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/tasks", map[string]any{"input": "hi", "session_id": sess.ID}, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body.String())
	}
	var ref taskRef
	decodeBody(t, rec, &ref)
	ctx := context.Background()
	child := &core.Task{ID: core.NewID(core.PrefixTask), AgentID: agent.ID, SessionID: "ses_child", ParentTaskID: ref.TaskID, State: core.TaskRunning, CreatedAt: core.Now()}
	if err := mem.CreateTask(ctx, child); err != nil {
		t.Fatal(err)
	}
	_ = mem.AppendEvent(ctx, &core.Event{ID: core.NewID(core.PrefixEvent), TaskID: ref.TaskID, Type: "x", At: core.Now()})
	dir, _ := srv.transcriptDir(sess.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if rec := doReq(t, h, "DELETE", "/v1/sessions/"+sess.ID, nil, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if len(cancelled) != 2 {
		t.Fatalf("cancelled %v, want the turn and its subagent", cancelled)
	}
	if _, err := mem.GetSession(ctx, sess.ID); err == nil {
		t.Fatal("session still stored")
	}
	if tasks, _ := mem.ListTasks(ctx, store.TaskFilter{}); len(tasks) != 0 {
		t.Fatalf("tasks left: %d", len(tasks))
	}
	if evs, _ := mem.ListEvents(ctx, ref.TaskID, 0, 0); len(evs) != 0 {
		t.Fatalf("events left: %d", len(evs))
	}
	if _, err := os.Stat(filepath.Dir(dir)); !os.IsNotExist(err) {
		t.Fatalf("session folder left: %v", err)
	}
	if rec := doReq(t, h, "DELETE", "/v1/sessions/"+sess.ID, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("second delete: %d", rec.Code)
	}
}

// TestDeleteSessionWithoutRecord: tasks whose session record is gone still
// show in the hub, so DELETE removes them too.
func TestDeleteSessionWithoutRecord(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	h := srv.Handler()
	ctx := context.Background()
	task := &core.Task{ID: core.NewID(core.PrefixTask), AgentID: "agt_x", SessionID: "ses_orphan", State: core.TaskCompleted, CreatedAt: core.Now()}
	if err := mem.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if rec := doReq(t, h, "DELETE", "/v1/sessions/ses_orphan", nil, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := mem.GetTask(ctx, task.ID); err == nil {
		t.Fatal("orphan task still stored")
	}
}
