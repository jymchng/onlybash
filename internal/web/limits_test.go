package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// What the settings of a folder take away, a browser can choose neither for a
// new conversation there nor for one that goes on.
func TestChoicesWithinTheSettings(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	l.allowNew("true")
	l.write(filepath.Join(l.dir, ".onlybash", "settings.json"),
		`{"availableModels":["fake-1","fake-2"],"maxEffortLevel":"high","modelSettings":{"fake-2":{"maxEffortLevel":"low"}}}`)
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	between := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"provider":"fake","model":"fake-1","providers":[{"name":"fake","models":["fake-1","fake-2","fake-3"]}]}`))
			return
		}
		l.daemon.Handler().ServeHTTP(w, r)
	}))
	defer between.Close()
	l.web.api = client.New(between.URL, client.WithToken(controlKey))

	for _, query := range []string{"", "?new=1"} {
		var got about
		b.get("/web/sessions/"+k.SessionID+"/about"+query, &got)
		if !slices.Equal(got.Models, []string{"fake-1", "fake-2"}) || got.Most["fake-1"] != "high" || got.Most["fake-2"] != "low" || !slices.Equal(got.Efforts, model.EffortLevels) {
			t.Errorf("%q: %+v", query, got)
		}
	}
	begin := func(id, name, effort string) (int, string) {
		return b.do("POST", "/web/conversations", map[string]string{"like": k.SessionID, "id": id, "text": "a new one", "model": name, "effort": effort}, nil)
	}
	for id, c := range map[string][3]string{
		"limits-1": {"fake-3", "", "not_offered"}, "limits-2": {"", "max", "effort_denied"}, "limits-3": {"fake-2", "medium", "effort_denied"},
	} {
		if st, out := begin(id, c[0], c[1]); st != 403 || !strings.Contains(out, c[2]) {
			t.Errorf("%v: %d %s", c, st, out)
		}
	}
	at := "/web/sessions/" + k.SessionID
	if st, out := b.do("POST", at+"/model", map[string]any{"model": "fake-3", "confirmed": true}, nil); st != 403 || !strings.Contains(out, "not_offered") {
		t.Errorf("%d %s", st, out)
	}
	if st, out := b.do("POST", at+"/send", map[string]any{"text": "x", "id": "limits-4", "effort": "xhigh"}, nil); st != 403 || !strings.Contains(out, "effort_denied") {
		t.Errorf("%d %s", st, out)
	}
	if all, err := l.api.ListSessions(context.Background(), nil); err != nil || len(all) != 1 {
		t.Errorf("%d conversations, %v", len(all), err)
	}

	st, out := begin("limits-5", "fake-2", "low")
	var in sent
	if st != 202 || json.Unmarshal([]byte(out), &in) != nil {
		t.Fatalf("%d %s", st, out)
	}
	if got := l.over(in.TaskID); got.Metadata[effortKey] != "low" {
		t.Errorf("%+v", got.Metadata)
	}
	if s, err := l.api.GetSession(context.Background(), in.SessionID); err != nil || s.Model != "fake-2" || s.Provider != "fake" {
		t.Errorf("%+v, %v", s, err)
	}
	// The same try after the server started again makes no second conversation.
	l.web.sending.mu.Lock()
	l.web.sending.done, l.web.sending.order = nil, nil
	l.web.sending.mu.Unlock()
	if st, again := begin("limits-5", "fake-2", "low"); st != 202 || !strings.Contains(again, in.SessionID) {
		t.Errorf("%d %s", st, again)
	}
	if all, err := l.api.ListSessions(context.Background(), nil); err != nil || len(all) != 2 {
		t.Errorf("%d conversations, %v", len(all), err)
	}
}
