package web

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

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
	if st, _ := post("send", map[string]any{"text": "x", "id": "message-4", "effort": "huge"}); st != 400 {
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
