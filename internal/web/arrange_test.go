package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// A browser pins and archives a conversation, and takes both back. That
// deletes nothing.
func TestArrange(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	for body, want := range map[string]int{`{}`: 400, `{"pinned":true,"archived":true}`: 400, `{"deleted":true}`: 400} {
		if st, got := b.do("POST", "/web/sessions/"+k.SessionID+"/list", json.RawMessage(body), nil); st != want {
			t.Errorf("%s: %d %s", body, st, got)
		}
	}
	for _, c := range []struct {
		body             string
		pinned, archived bool
	}{{`{"pinned":true}`, true, false}, {`{"archived":true}`, true, true}, {`{"pinned":false}`, false, true}, {`{"archived":false}`, false, false}} {
		if st, got := b.do("POST", "/web/sessions/"+k.SessionID+"/list", json.RawMessage(c.body), nil); st != 200 {
			t.Fatalf("%s: %d %s", c.body, st, got)
		}
		s, err := l.api.GetSession(context.Background(), k.SessionID)
		if err != nil || s.Pinned != c.pinned || s.Archived != c.archived {
			t.Errorf("%s: %+v, %v", c.body, s, err)
		}
		var a about
		if _, body := b.do("GET", "/web/sessions/"+k.SessionID+"/about", nil, nil); json.Unmarshal([]byte(body), &a) != nil || a.Pinned != c.pinned || a.Archived != c.archived {
			t.Errorf("%s: %s", c.body, body)
		}
	}
	if _, body := b.do("GET", "/v1/sessions/"+k.SessionID+"/transcript", nil, nil); !strings.Contains(body, "hello") {
		t.Errorf("the conversation: %s", body)
	}
}

// A new conversation begins with a model that its provider offers and with an
// effort; what is refused leaves nothing behind.
func TestBeginWithModelAndEffort(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	at := "/web/sessions/" + k.SessionID + "/about?new=1"
	if st, _ := b.do("GET", at, nil, nil); st != 403 {
		t.Errorf("while it is off: %d", st)
	}
	l.allowNew("true")
	var a about
	st, body := b.do("GET", at, nil, nil)
	if st != 200 || json.Unmarshal([]byte(body), &a) != nil || a.Model == "" || len(a.Efforts) == 0 {
		t.Fatalf("%d %s", st, body)
	}
	begin := func(id, model, effort string) (int, string) {
		return b.do("POST", "/web/conversations", map[string]string{"like": k.SessionID, "id": id, "text": "a new one", "model": model, "effort": effort}, nil)
	}
	for id, c := range map[string][2]string{"begin-m-1": {"somebody-elses", ""}, "begin-m-2": {"", "very enormous"}} {
		if st, body := begin(id, c[0], c[1]); st != 403 && st != 400 {
			t.Errorf("%v: %d %s", c, st, body)
		}
	}
	if all, err := l.api.ListSessions(context.Background(), nil); err != nil || len(all) != 1 {
		t.Errorf("%d conversations, %v", len(all), err)
	}
	st, body = begin("begin-m-3", a.Model, "high")
	var out sent
	if st != 202 || json.Unmarshal([]byte(body), &out) != nil {
		t.Fatalf("%d %s", st, body)
	}
	if got := l.over(out.TaskID); got.Metadata[effortKey] != "high" || got.SessionID == k.SessionID {
		t.Errorf("%+v", got)
	}

	// The session of a model other than the folder's.
	s, err := l.api.CreateSessionOn(context.Background(), "agt_w", l.dir, "another-1", "fake")
	if err != nil || s.Model != "another-1" || s.Provider != "fake" {
		t.Fatalf("%+v, %v", s, err)
	}
	l.web.unused(context.Background(), s.ID, context.DeadlineExceeded)
	l.web.unused(context.Background(), s.ID, &client.APIError{Status: 502})
	if _, err := l.api.GetSession(context.Background(), s.ID); err != nil {
		t.Errorf("a conversation that may have begun was deleted: %v", err)
	}
	l.web.unused(context.Background(), s.ID, &client.APIError{Status: 409})
	if _, err := l.api.GetSession(context.Background(), s.ID); err == nil {
		t.Error("the session of a refused conversation is still there")
	}
}
