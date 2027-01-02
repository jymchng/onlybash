package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

func (w *wakeHarness) messageState(sid, id string) (out api.MessageState) {
	w.t.Helper()
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/sessions/"+sid+"/messages/"+id, nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
		w.t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return out
}

// A sender that waits for the answer is told which turn has read its message.
func TestWhichTurnReadAMessage(t *testing.T) {
	const post = "?from_agent=true&from=other:ses_x&task_id="
	t.Run("the turn after a no", func(t *testing.T) {
		w, sid, meta := declinedHarness(t)
		later := w.sayNo(sid, meta, func(turn string) {
			w.postMessage(sid, post+turn, `{"id":"msg_1","text":"which branch?"}`)
			if got := w.messageState(sid, "msg_1"); got.Status != "queued" || got.TaskID != "" {
				t.Errorf("before the no: %+v", got)
			}
		})
		if len(later) != 1 {
			t.Fatalf("%d turns", len(later))
		}
		if got := w.messageState(sid, "msg_1"); got.Status != "read" || got.TaskID != later[0].ID || got.Blocked {
			t.Errorf("%+v, want the turn %s", got, later[0].ID)
		}
	})
	t.Run("none after one that is cancelled while the model answers, then the next", func(t *testing.T) {
		begun, goOn := make(chan struct{}), make(chan struct{})
		w, _ := unreadHarness(t, Options{}, func(req model.Request) *model.Response {
			if lastMessage(req) == "think" {
				close(begun)
				<-goOn
			}
			return nil
		})
		meta := map[string]string{InteractiveKey: "true", ProjectDirKey: t.TempDir()}
		sid := w.session(meta)
		start := func(text string) string {
			ask := map[string]string{testMode: string(core.PermManual)}
			for k, v := range meta {
				ask[k] = v
			}
			return w.start(sid, text, ask)
		}
		turn := start("think")
		<-begun
		w.postMessage(sid, post+turn, `{"id":"msg_1","text":"which branch?"}`)
		w.h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/tasks/"+turn+"/cancel", strings.NewReader("{}")))
		close(goOn)
		if got := waitTask(t, w.srv, turn); got.State != core.TaskCancelled {
			t.Fatalf("%s", got.State)
		}
		eventually(t, "tries over", func() bool { return !w.srv.turns.inTurn(sid) && w.srv.turns.pending() == 0 })
		if got := w.messageState(sid, "msg_1"); got.Status != "queued" || got.TaskID != "" {
			t.Errorf("after the cancelled turn %s: %+v", turn, got)
		}
		next := start("hello")
		waitTask(t, w.srv, next)
		if got := w.messageState(sid, "msg_1"); got.Status != "read" || got.TaskID != next {
			t.Errorf("%+v, want the turn %s", got, next)
		}
	})
}
