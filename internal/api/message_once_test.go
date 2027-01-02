package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// The daemon of a host starts again after a turn has read a message and before
// its sender got the answer. The same message, sent again, does not count as
// one that nobody has read: the sender would start a turn with it.
func TestMessageSentAgainAfterARestart(t *testing.T) {
	srv, mem := newTestAPI(t)
	srv.SetShells(runtime.NewShells())
	ctx := context.Background()
	now := core.Now()
	if err := mem.CreateSession(ctx, &core.Session{ID: "ses_1", AgentID: "agt_1", Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now, Version: 1}); err != nil {
		t.Fatal(err)
	}
	task := func(id string, began, ended time.Time, meta map[string]string) {
		t.Helper()
		k := &core.Task{ID: id, AgentID: "agt_1", SessionID: "ses_1", State: core.TaskCompleted, Metadata: meta, CreatedAt: began, FinishedAt: &ended, Version: 1}
		if err := mem.CreateTask(ctx, k); err != nil {
			t.Fatal(err)
		}
		if err := mem.AppendEvent(ctx, &core.Event{ID: core.NewID(core.PrefixEvent), TaskID: id, SessionID: "ses_1", Type: "user.message", At: ended,
			Data: map[string]any{"ids": []string{"msg_in_" + id}, "texts": []string{"x"}}}); err != nil {
			t.Fatal(err)
		}
	}
	start := srv.began
	task("tsk_read", start.Add(-time.Hour), start.Add(-time.Second), nil)
	task("tsk_own", start.Add(-time.Second), start.Add(time.Second), map[string]string{core.MetaMessageID: "msg_own"})
	task("tsk_old", start.Add(-2*time.Hour), start.Add(-time.Hour), nil)
	for _, c := range []struct {
		id, query string
		want      int
	}{
		{"msg_in_tsk_read", "?from_agent=true&task_id=tsk_read", http.StatusAccepted},
		{"msg_own", "?from_agent=true&task_id=tsk_read", http.StatusAccepted},
		{"msg_new", "?from_agent=true&task_id=tsk_read", http.StatusConflict},
		{"msg_in_tsk_old", "?from_agent=true&task_id=tsk_old", http.StatusConflict}, // nobody sends for an hour
		{"msg_in_tsk_read", "?task_id=tsk_read", http.StatusConflict},               // a terminal has its own way
	} {
		if got := doReq(t, srv.Handler(), http.MethodPost, "/v1/sessions/ses_1/messages"+c.query, map[string]string{"id": c.id, "text": "x"}, nil); got.Code != c.want {
			t.Errorf("%s%s: %d %s", c.id, c.query, got.Code, got.Body)
		}
	}
	// A sender that waits is told which turn read its message.
	for id, want := range map[string]string{"msg_in_tsk_read": `"task_id":"tsk_read"`, "msg_own": `"task_id":"tsk_own"`, "msg_new": "not_found"} {
		if got := doReq(t, srv.Handler(), http.MethodGet, "/v1/sessions/ses_1/messages/"+id, nil, nil); !strings.Contains(got.Body.String(), want) {
			t.Errorf("%s: %d %s", id, got.Code, got.Body)
		}
	}
}
