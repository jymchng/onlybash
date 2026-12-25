package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// TestAgentDeletesOnlyWhatItMade: a process below a session cannot delete a
// conversation; what `-p --no-session-persistence` and the terminal client
// clean up after themselves still goes, and so does a request that nothing is
// known about, as every one is on macOS and Windows.
func TestAgentDeletesOnlyWhatItMade(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	why := FromCommand
	srv.SetPersonCheck(func(*http.Request) string { return why })
	cancelled := 0
	srv.CancelTask = func(string) { cancelled++ }
	h := srv.Handler()
	ctx := context.Background()
	add := func(id string, change func(*core.Session), tasks ...map[string]string) {
		t.Helper()
		s := &core.Session{ID: id, AgentID: "agt_x", Status: core.SessionIdle, CreatedAt: core.Now()}
		if change != nil {
			change(s)
		}
		if err := mem.CreateSession(ctx, s); err != nil {
			t.Fatal(err)
		}
		for _, md := range tasks {
			if err := mem.CreateTask(ctx, &core.Task{ID: core.NewID(core.PrefixTask), AgentID: "agt_x", SessionID: id, State: core.TaskCompleted, Metadata: md, CreatedAt: core.Now()}); err != nil {
				t.Fatal(err)
			}
		}
	}
	gone, spent := map[string]string{"no_session_persistence": "true"}, map[string]string{"no_spending": "true"}
	mirror := func(s *core.Session) { s.Remote = &core.RemoteRef{Host: "box", SessionID: "ses_far"} }
	add("ses_talk", nil, nil)
	add("ses_mixed", nil, gone, nil)
	add("ses_named", func(s *core.Session) { s.Title = "plan" })
	add("ses_kept", func(s *core.Session) { s.Background = true })
	add("ses_pinned", func(s *core.Session) { s.Pinned = true })
	add("ses_spawned", func(s *core.Session) { s.SpawnedBy = &core.SpawnOrigin{SessionID: "ses_talk"} })
	add("box:ses_far", mirror)
	add("ses_gone", nil, gone)
	add("ses_stream", nil, spent, spent)
	add("ses_empty", nil)

	del := func(id string, want int) {
		t.Helper()
		rec := doReq(t, h, "DELETE", "/v1/sessions/"+id, nil, nil)
		if rec.Code != want || want == http.StatusUnprocessableEntity && !strings.Contains(rec.Body.String(), "onlybash agents") {
			t.Errorf("%s: %d %s, want %d", id, rec.Code, rec.Body.String(), want)
		}
	}
	for _, id := range []string{"ses_talk", "ses_mixed", "ses_named", "ses_kept", "ses_pinned", "ses_spawned", "box:ses_far?on_host=true"} {
		del(id, http.StatusUnprocessableEntity)
		id, _, _ = strings.Cut(id, "?")
		if _, err := mem.GetSession(ctx, id); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	if cancelled != 0 {
		t.Error("a refused request stopped a turn")
	}
	for _, id := range []string{"ses_gone", "ses_stream", "ses_empty", "box:ses_far"} {
		del(id, http.StatusNoContent)
	}
	del("ses_nobody", http.StatusNotFound)
	why = "the program that sent this cannot be identified" // another computer
	del("ses_talk", http.StatusNoContent)
	why = "" // a person, and every request on macOS and Windows
	del("ses_mixed", http.StatusNoContent)
}
