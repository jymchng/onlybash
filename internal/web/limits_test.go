package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// offers has the provider offer names, a JSON list; the lab's own is fake-1.
func (l *lab) offers(names string) {
	between := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"provider":"fake","model":"fake-1","providers":[{"name":"fake","models":` + names + `}]}`))
			return
		}
		l.daemon.Handler().ServeHTTP(w, r)
	}))
	l.t.Cleanup(between.Close)
	l.web.api = client.New(between.URL, client.WithToken(controlKey))
}

// What the settings of a folder take away, a browser can choose neither for a
// new conversation there nor for one that goes on.
func TestChoicesWithinTheSettings(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	l.allowNew("true")
	l.write(filepath.Join(l.dir, ".onlybash", "settings.json"),
		`{"availableModels":["fake-1","fake-2"],"maxEffortLevel":"high","modelSettings":{"fake-2":{"maxEffortLevel":"low"}}}`)
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	l.offers(`["fake-1","fake-2","fake-3"]`)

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
	for id, effort := range map[string]string{"limits-4": "xhigh", "limits-8": "turbo"} {
		if st, out := b.do("POST", at+"/send", map[string]any{"text": "x", "id": id, "effort": effort}, nil); st != 403 || !strings.Contains(out, "effort_denied") {
			t.Errorf("%s: %d %s", effort, st, out)
		}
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

// A level of one's own has no rank, so a browser gets it only where there is no
// limit (card #539).
func TestLevelOfOnesOwnWithinTheSettings(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	l.allowNew("true")
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	begin := func(id string) (int, string) {
		return b.do("POST", "/web/conversations", map[string]string{"like": k.SessionID, "id": id, "text": "a new one", "effort": "turbo"}, nil)
	}
	st, out := begin("own-level-1")
	var in sent
	if st != 202 || json.Unmarshal([]byte(out), &in) != nil {
		t.Fatalf("without a limit: %d %s", st, out)
	}
	if got := l.over(in.TaskID); got.Metadata[effortKey] != "turbo" {
		t.Errorf("%v", got.Metadata)
	}
	for i, most := range []string{"low", "xhigh"} {
		l.write(filepath.Join(l.dir, ".onlybash", "settings.json"), `{"maxEffortLevel":"`+most+`"}`)
		if st, out := begin("own-level-" + strconv.Itoa(i+2)); st != 403 || !strings.Contains(out, "effort_denied") {
			t.Errorf("limit %s: %d %s", most, st, out)
		}
	}
}

// The model that a new conversation would have is no exception: denied, it is
// neither named as the usual one nor taken. One that the provider does not list
// stays, for the settings say nothing against it.
func TestItsOwnModelIsDenied(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	l.allowNew("true")
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	begin := func(id, name string) (int, string) {
		return b.do("POST", "/web/conversations", map[string]string{"like": k.SessionID, "id": id, "text": "a new one", "model": name}, nil)
	}
	at := "/web/sessions/" + k.SessionID + "/about?new=1"

	l.offers(`["fake-2"]`)
	var got about
	b.get(at, &got)
	if got.Model != "fake-1" {
		t.Errorf("not listed, and not denied: %+v", got)
	}
	if st, out := begin("its-own-1", "fake-1"); st != 202 {
		t.Errorf("not listed, and not denied: %d %s", st, out)
	}

	l.offers(`["fake-1","fake-2"]`)
	l.write(filepath.Join(l.dir, ".onlybash", "settings.json"), `{"availableModels":["fake-2"]}`)
	got = about{}
	b.get(at, &got)
	if got.Model != "" || !slices.Equal(got.Models, []string{"fake-2"}) {
		t.Errorf("denied: %+v", got)
	}
	if st, out := begin("its-own-2", "fake-1"); st != 403 || !strings.Contains(out, "not_offered") {
		t.Errorf("denied: %d %s", st, out)
	}
	if st, out := begin("its-own-3", "fake-2"); st != 202 {
		t.Errorf("the one that is allowed: %d %s", st, out)
	}
}
