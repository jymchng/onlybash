package api

import (
	"net/http"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #432: archiving hides a session and deletes nothing; a message brings
// it back.
func TestArchivedSession(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	agent := createTestAgent(t, h, "archive")
	var sess, other core.Session
	decodeBody(t, doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil), &sess)
	decodeBody(t, doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil), &other)
	send := func(body map[string]any) {
		t.Helper()
		if rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/tasks", body, nil); rec.Code != http.StatusAccepted {
			t.Fatalf("send: %d %s", rec.Code, rec.Body)
		}
	}
	archived := func() int {
		t.Helper()
		var out struct{ Sessions []core.Session }
		decodeBody(t, doReq(t, h, "GET", "/v1/sessions?archived=true&slim=true", nil, nil), &out)
		for _, s := range out.Sessions {
			if s.ID != sess.ID || !s.Archived {
				t.Fatalf("listed %+v", s)
			}
		}
		return len(out.Sessions)
	}
	set := func(on bool) {
		t.Helper()
		if rec := doReq(t, h, "PATCH", "/v1/sessions/"+sess.ID, map[string]any{"archived": on}, nil); rec.Code != http.StatusOK {
			t.Fatalf("archive %v: %d %s", on, rec.Code, rec.Body)
		}
	}
	send(map[string]any{"input": "before", "session_id": sess.ID})
	for _, step := range []struct {
		do   func()
		want int
	}{
		{func() {}, 0},
		{func() { set(true) }, 1},
		{func() { set(false) }, 0},
		{func() { set(true) }, 1},
		{func() { send(map[string]any{"input": "hello", "session_id": other.ID}) }, 1},
		{func() { send(map[string]any{"input": "back", "session_id": sess.ID}) }, 0},
	} {
		step.do()
		if n := archived(); n != step.want {
			t.Fatalf("%d archived, want %d", n, step.want)
		}
	}
	var tasks struct{ Tasks []core.Task }
	decodeBody(t, doReq(t, h, "GET", "/v1/tasks?session_id="+sess.ID, nil, nil), &tasks)
	if len(tasks.Tasks) != 2 {
		t.Fatalf("%d of its 2 turns are left", len(tasks.Tasks))
	}
}
