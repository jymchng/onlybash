package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func (b *browser) about(session string) (out about) {
	b.l.t.Helper()
	b.get("/web/sessions/"+session+"/about", &out)
	return out
}

func TestRename(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	at := "/web/sessions/" + k.SessionID + "/title"
	if st, body := b.do("POST", at, map[string]any{"title": "  Harbour \n plans\u202e "}, nil); st != 200 || !strings.Contains(body, `"Harbour plans\\u202e"`) {
		t.Errorf("%d %s", st, body)
	}
	if s, err := l.api.GetSession(context.Background(), k.SessionID); err != nil || s.Title != `Harbour plans\u202e` || s.TitleAuto {
		t.Errorf("%+v %v", s, err)
	}
	for _, body := range []any{map[string]any{}, map[string]any{"title": strings.Repeat("é", 61)}, map[string]any{"title": "x", "permission_mode": "bypassPermissions"}} {
		if st, out := b.do("POST", at, body, nil); st != 400 {
			t.Errorf("%v: %d %s", body, st, out)
		}
	}
	if st, _ := b.do("POST", at, map[string]any{"title": ""}, nil); st != 200 || b.about(k.SessionID).Title != "" {
		t.Error("the name stays")
	}
	if st, _ := b.do("POST", "/web/sessions/ses_none/title", map[string]any{"title": "x"}, nil); st != 404 {
		t.Errorf("no such conversation: %d", st)
	}
}

// The model is one of the conversation's provider, and the effort goes with a
// message; both hold for the turns after it.
func TestModelAndEffort(t *testing.T) {
	var asked []model.Request
	l := newLab(t, func(_ context.Context, req model.Request) model.Message {
		asked = append(asked, req)
		return say("fine")
	})
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, map[string]string{"effort": "low", runtime.UltracodeKey: "true"}).ID)
	got := b.about(k.SessionID)
	if got.Effort != "low" || got.CannotSend != "" || got.Cost.Turns != 1 || !slices.Equal(got.Efforts, model.EffortLevels) {
		t.Errorf("%+v", got)
	}
	post := func(what string, body any) (int, string) {
		t.Helper()
		return b.do("POST", "/web/sessions/"+k.SessionID+"/"+what, body, nil)
	}
	for _, name := range []string{"another-model", "../x"} {
		if st, out := post("model", map[string]any{"model": name}); st != 403 || !strings.Contains(out, "not_offered") {
			t.Errorf("%s: %d %s", name, st, out)
		}
	}
	for _, body := range []any{map[string]any{}, map[string]any{"model": "fake-1", "provider": "other"}} {
		if st, out := post("model", body); st != 400 {
			t.Errorf("%v: %d %s", body, st, out)
		}
	}

	// The effort: of this message's turn and of the next one.
	turn := func(id string, more map[string]any) *core.Task {
		t.Helper()
		body := map[string]any{"text": "go on", "id": id}
		for k, v := range more {
			body[k] = v
		}
		st, out := post("send", body)
		var in sent
		if st != 202 || json.Unmarshal([]byte(out), &in) != nil {
			t.Fatalf("%d %s", st, out)
		}
		return l.over(in.TaskID)
	}
	if m := turn("message-1", map[string]any{"effort": "high"}).Metadata; m["effort"] != "high" || m[runtime.UltracodeKey] != "" {
		t.Errorf("%v", m)
	}
	if m := turn("message-2", nil).Metadata; m["effort"] != "high" {
		t.Errorf("%v", m)
	}
	if m := turn("message-3", map[string]any{"effort": "auto"}).Metadata; m["effort"] != "" {
		t.Errorf("%v", m)
	}
	if m := turn("message-6", map[string]any{"effort": "turbo"}).Metadata; m["effort"] != "turbo" || asked[len(asked)-1].Effort != "turbo" {
		t.Errorf("a level of one's own: %v, asked %q", m, asked[len(asked)-1].Effort)
	}
	if got := b.about(k.SessionID); got.Effort != "turbo" || !slices.Contains(got.Efforts, "turbo") || len(model.EffortLevels) != 5 {
		t.Errorf("%+v", got)
	}
	if st, _ := post("send", map[string]any{"text": "x", "id": "message-4", "effort": "hihg"}); st != 400 {
		t.Errorf("an effort that is none: %d", st)
	}

	// Where a variable sets it, it cannot be changed here.
	k = l.over(l.turn("hello", core.PermManual, map[string]string{"effort": "low", runtime.EffortFixedKey: "true"}).ID)
	if got := b.about(k.SessionID); !got.EffortFixed {
		t.Errorf("%+v", got)
	}
	if st, out := post("send", map[string]any{"text": "x", "id": "message-5", "effort": "high"}); st != 409 || !strings.Contains(out, "effort_fixed") {
		t.Errorf("%d %s", st, out)
	}

	// Without permission checks nothing is changed from here.
	k = l.over(l.turn("hello", core.PermBypass, nil).ID)
	if got := b.about(k.SessionID); got.CannotSend == "" {
		t.Errorf("%+v", got)
	}
	if st, out := post("model", map[string]any{"model": "fake-1"}); st != 403 || !strings.Contains(out, "not_from_browser") {
		t.Errorf("%d %s", st, out)
	}
}

// A switch goes to the daemon with the conversation's own provider. A hook's
// question needs a yes, and a daemon that refuses this server signs no
// browser out.
func TestSwitchModel(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	var got map[string]any
	status, reply := 200, `{"session_id":"x","hook_messages":["seen\u202e"]}`
	between := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/models":
			_, _ = w.Write([]byte(`{"provider":"other","providers":[{"name":"fake","models":["fake-1","fake-2"]},{"name":"other","models":["other-1"]}]}`))
		case r.Method == http.MethodPatch:
			got = nil
			_ = json.NewDecoder(r.Body).Decode(&got)
			w.WriteHeader(status)
			_, _ = w.Write([]byte(reply))
		default:
			l.daemon.Handler().ServeHTTP(w, r)
		}
	}))
	defer between.Close()
	l.web.api = client.New(between.URL, client.WithToken(controlKey))
	post := func(name string, confirmed bool) (int, string) {
		return b.do("POST", "/web/sessions/"+k.SessionID+"/model", map[string]any{"model": name, "confirmed": confirmed}, nil)
	}
	if v := b.about(k.SessionID); v.Model != "fake-1" || v.Provider != "fake" || !slices.Equal(v.Models, []string{"fake-1", "fake-2"}) {
		t.Errorf("%+v", v)
	}
	if st, out := post("other-1", true); st != 403 || got != nil {
		t.Errorf("a model of another provider: %d %s %v", st, out, got)
	}
	if st, out := post("fake-2", false); st != 200 || !strings.Contains(out, `seen\\u202e`) || got["model"] != "fake-2" || got["provider"] != "fake" || got["source"] != "picker" || got["confirmed"] != false {
		t.Errorf("%d %s %v", st, out, got)
	}
	status, reply = 409, `{"error":{"code":"model_switch_ask","message":"Sure?"}}`
	if st, out := post("fake-2", false); st != 409 || !strings.Contains(out, "confirm_required") || !strings.Contains(out, "Sure?") {
		t.Errorf("%d %s", st, out)
	}
	status, reply = 401, `{"error":{"code":"unauthorized","message":"no"}}`
	if st, out := post("fake-2", true); st != 502 || got["confirmed"] != true {
		t.Errorf("%d %s %v", st, out, got)
	}
}

func TestCost(t *testing.T) {
	t.Parallel()
	usd := func(x float64) *float64 { return &x }
	over := func(s *core.TaskSpending) *core.Task { return &core.Task{State: core.TaskCompleted, Spent: s} }
	for _, c := range []struct {
		tasks []*core.Task
		want  cost
	}{
		{nil, cost{}},
		{[]*core.Task{over(nil), {State: core.TaskRunning}}, cost{Turns: 1}},
		{[]*core.Task{over(&core.TaskSpending{SpendingGroup: core.SpendingGroup{Tokens: 10, UnpricedTokens: 10}})}, cost{Turns: 1, Tokens: 10, Unpriced: 10}},
		{[]*core.Task{over(&core.TaskSpending{SpendingGroup: core.SpendingGroup{Tokens: 10, UnpricedTokens: 4, CostUSD: usd(.5)}, OthersUSD: .25}), over(&core.TaskSpending{SpendingGroup: core.SpendingGroup{Tokens: 5, CostUSD: usd(1)}})},
			cost{Turns: 2, Tokens: 15, Unpriced: 4, USD: usd(1.75)}},
	} {
		got := costOf(c.tasks)
		if (got.USD == nil) != (c.want.USD == nil) || got.USD != nil && *got.USD != *c.want.USD {
			t.Errorf("%+v: %v", c.want, got.USD)
		}
		got.USD, c.want.USD = nil, nil
		if got != c.want {
			t.Errorf("%+v, not %+v", got, c.want)
		}
	}
}
