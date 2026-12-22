package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestListDecodersIgnoreNextCursor is S32-6: an older client decoder reads the
// named array and ignores the additive next_cursor field.
func TestListDecodersIgnoreNextCursor(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks":
			_, _ = w.Write([]byte(`{"tasks":[{"task_id":"tsk_1"}],"next_cursor":"eyJ0IjoiMjAyNi0xMi0yMVQxMDoxMToxMloiLCJpIjoidHNrXzEifQ"}`))
		case "/v1/sessions":
			_, _ = w.Write([]byte(`{"sessions":[{"session_id":"ses_1"}],"next_cursor":"abc"}`))
		case "/v1/agents":
			_, _ = w.Write([]byte(`{"agents":[{"id":"agt_1"}],"next_cursor":"abc"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := New(srv.URL)
	ctx := context.Background()
	tasks, err := c.ListTasks(ctx, nil)
	if err != nil || len(tasks) != 1 || tasks[0].ID != "tsk_1" {
		t.Fatalf("tasks = %v, %v", tasks, err)
	}
	sessions, err := c.ListSessions(ctx, nil)
	if err != nil || len(sessions) != 1 || sessions[0].ID != "ses_1" {
		t.Fatalf("sessions = %v, %v", sessions, err)
	}
	agents, err := c.ListAgents(ctx, AgentListFilter{})
	if err != nil || len(agents) != 1 || agents[0].ID != "agt_1" {
		t.Fatalf("agents = %v, %v", agents, err)
	}
}
