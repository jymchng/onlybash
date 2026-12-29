package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// declinedHarness has a session whose turn "deploy" asks about a command, and
// that answers everything else with "answer to" the last message.
func declinedHarness(t *testing.T) (w *wakeHarness, sid string, meta map[string]string) {
	t.Helper()
	w, _ = unreadHarness(t, Options{}, func(req model.Request) *model.Response {
		if lastMessage(req) == "deploy" {
			return toolCall("c1", "bash", map[string]any{"command": "make deploy"})
		}
		if lastMessage(req) == "go on" { // the answer is all that the model was told
			var all strings.Builder
			for _, m := range req.Messages {
				all.WriteString(m.Content + "\n")
			}
			r, _ := say(all.String())
			return r
		}
		return nil
	})
	meta = map[string]string{InteractiveKey: "true", ProjectDirKey: t.TempDir()}
	return w, w.session(meta), meta
}

// sayNo lets the turn "deploy" ask, runs while it does, declines, and waits
// until the session is quiet. It returns the turns that came by themselves.
func (w *wakeHarness) sayNo(sid string, meta map[string]string, while func(turn string)) []*core.Task {
	w.t.Helper()
	ask := map[string]string{testMode: string(core.PermManual)}
	for k, v := range meta {
		ask[k] = v
	}
	turn := w.start(sid, "deploy", ask)
	a := w.asked(turn)
	while(turn)
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/approvals/"+a.ID+"/decision", strings.NewReader(`{"decision":"denied"}`)))
	if rec.Code != 200 {
		w.t.Fatalf("deny: %d %s", rec.Code, rec.Body)
	}
	if got := waitTask(w.t, w.srv, turn); got.State != core.TaskCompleted {
		w.t.Fatalf("the declined turn: %s %s", got.State, got.Error)
	}
	// The turn is over a moment before what it left is taken up.
	eventually(w.t, "tries over", func() bool {
		return !w.srv.turns.inTurn(sid) && w.srv.shells.NextMessage(sid) == nil && w.srv.turns.pending() == 0
	})
	w.quiet(sid)
	all, err := w.srv.Store.ListTasks(context.Background(), store.TaskFilter{SessionID: sid})
	if err != nil {
		w.t.Fatal(err)
	}
	var later []*core.Task
	for i, k := range all {
		if k.ID == turn {
			later = all[i+1:]
		}
	}
	return later
}

func (w *wakeHarness) postMessage(sid, query, body string) {
	w.t.Helper()
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/sessions/"+sid+"/messages"+query, strings.NewReader(body)))
	if rec.Code != 202 {
		w.t.Fatalf("post: %d %s", rec.Code, rec.Body)
	}
}

// A "no" ends the turn before it reads what came meanwhile. A message that no
// client will send again gets a turn of its own.
func TestDeclinedKeepsWhatNobodySendsAgain(t *testing.T) {
	t.Run("another agent's message", func(t *testing.T) {
		w, sid, meta := declinedHarness(t)
		later := w.sayNo(sid, meta, func(turn string) {
			w.postMessage(sid, "?from_agent=true&from=other:ses_x&task_id="+turn, `{"text":"which branch?"}`)
		})
		if len(later) != 1 || !strings.Contains(later[0].Result, "which branch?") {
			t.Fatalf("%d turns, want one that answers: %+v", len(later), later)
		}
		if later[0].Metadata["message_from"] != "other:ses_x" || typedByPerson(later[0]) {
			t.Errorf("metadata %v", later[0].Metadata)
		}
	})
	t.Run("a sender without a name is no person", func(t *testing.T) {
		w, sid, meta := declinedHarness(t)
		later := w.sayNo(sid, meta, func(string) { w.postMessage(sid, "?from_agent=true", `{"text":"which branch?"}`) })
		if len(later) != 1 || typedByPerson(later[0]) {
			t.Fatalf("turns %+v", later)
		}
	})
	t.Run("/background PROMPT", func(t *testing.T) {
		w, sid, meta := declinedHarness(t)
		later := w.sayNo(sid, meta, func(string) {
			w.postMessage(sid, "?stays=true", `{"id":"m1","text":"only build it","file_mentions":["a.txt"]}`)
		})
		if len(later) != 1 || !strings.Contains(later[0].Result, "only build it") {
			t.Fatalf("%d turns, want one that answers: %+v", len(later), later)
		}
		if k := later[0]; !typedByPerson(k) || k.Metadata[core.MetaFileMentions] != "a.txt" || k.Metadata[InteractiveKey] != "true" {
			t.Errorf("not the person's turn: %v", k.Metadata)
		}
	})
	t.Run("the terminal left", func(t *testing.T) {
		w, sid, meta := declinedHarness(t)
		later := w.sayNo(sid, meta, func(string) {
			w.postMessage(sid, "", `{"id":"m1","text":"only build it"}`)
			w.postMessage(sid, "", `{"id":"m2","text":"from another terminal"}`)
			rec := httptest.NewRecorder()
			w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/sessions/"+sid+"/messages/leave?id=m1", nil))
		})
		if len(later) != 1 || !strings.Contains(later[0].Result, "only build it") || strings.Contains(later[0].Result, "another terminal") {
			t.Fatalf("turns %+v", later)
		}
	})
	t.Run("the terminal is there", func(t *testing.T) {
		w, sid, meta := declinedHarness(t)
		if later := w.sayNo(sid, meta, func(string) { w.postMessage(sid, "", `{"id":"m1","text":"only build it"}`) }); len(later) != 0 {
			t.Fatalf("the terminal sends it again, and so did the daemon: %+v", later)
		}
	})
}

// /ship and /steward start from a line that a person sends now, not from one
// that is left over after a "no".
func TestDeclinedStartsNoShip(t *testing.T) {
	for _, line := range []string{"/ship", "/steward 12"} {
		for how, query := range map[string]string{"/background": "?stays=true", "the terminal left": "", "an agent": "?from_agent=true&from=other:ses_x"} {
			w, sid, meta := declinedHarness(t)
			later := w.sayNo(sid, meta, func(string) {
				w.postMessage(sid, query, `{"id":"m1","text":"`+line+`"}`)
				w.h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/sessions/"+sid+"/messages/leave?id=m1", nil))
			})
			if len(later) != 1 || !strings.Contains(later[0].Result, "Nothing started") {
				t.Errorf("%s, %s: %+v", line, how, later)
			}
		}
	}
}
