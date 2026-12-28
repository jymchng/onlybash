package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func TestSpendingReport(t *testing.T) {
	srv, mem := newTestAPI(t)
	get := func(query string, status int) (r core.SpendingReport, body string) {
		t.Helper()
		w := doReq(t, srv.Handler(), http.MethodGet, "/v1/spending"+query, nil, nil)
		if w.Code != status {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body)
		}
		_ = json.Unmarshal(w.Body.Bytes(), &r)
		return r, w.Body.String()
	}
	if r, body := get("", 200); r.Days != 7 || r.Total.Tokens != 0 || !strings.Contains(body, `"by_day":[]`) {
		t.Errorf("empty: %s", body)
	}
	day := func(ago int) string { return time.Now().AddDate(0, 0, -ago).Format(time.DateOnly) }
	for _, s := range []core.Spending{
		{Day: day(0), Project: "/a", Model: "priced", InputTokens: 100, CostUSD: 1},
		{Day: day(0), Project: "/b", Model: "unpriced", InputTokens: 50, UnpricedTokens: 50},
		{Day: day(6), Project: "/b", Model: "priced", InputTokens: 10, CacheReadTokens: 900, CostUSD: 2},
		{Day: day(6), Project: "/b", Model: "free", InputTokens: 7},
		{Day: day(7), Project: "/old", Model: "priced", InputTokens: 1, CostUSD: 9},
	} {
		if err := mem.AddSpending(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	r, body := get("", 200)
	names := func(gs []core.SpendingGroup) string {
		var out []string
		for _, g := range gs {
			out = append(out, g.Name)
		}
		return strings.Join(out, " ")
	}
	if r.From != day(6) || r.To != day(0) || *r.Total.CostUSD != 3 || r.Total.Tokens != 1067 || r.Total.UnpricedTokens != 50 {
		t.Errorf("total: %s", body)
	}
	if got := names(r.ByDay) + "|" + names(r.ByProject) + "|" + names(r.ByModel); got != day(0)+" "+day(6)+"|/b /a|priced unpriced free" {
		t.Errorf("order: %s", got)
	}
	if m := r.ByModel; m[1].CostUSD != nil || m[2].CostUSD == nil || *m[2].CostUSD != 0 {
		t.Errorf("unknown and free: %s", body)
	}
	if r, _ := get("?days=1", 200); r.Total.Tokens != 150 {
		t.Errorf("today: %+v", r.Total)
	}
	if r, body := get("?days=all", 200); r.Days != 0 || r.From != "" || *r.Total.CostUSD != 12 || len(r.ByDay) > 2 || len(r.ByDay[0].Name) != len("2026-12") {
		t.Errorf("all: %s", body)
	}
	for _, q := range []string{"?days=0", "?days=-1", "?days=x", "?days=99999"} {
		get(q, 400)
	}
}

// Card #483: the same model at two providers was one line.
func TestSpendingByProviderAndModel(t *testing.T) {
	srv, mem := newTestAPI(t)
	today := time.Now().Format(time.DateOnly)
	for _, s := range []core.Spending{
		{Day: today, Model: "m", Provider: "work", InputTokens: 10, CostUSD: 1},
		{Day: today, Model: "m", Provider: "home", InputTokens: 20, CostUSD: 2, Session: "ses_a"},
		{Day: today, Model: "m", Provider: "home", InputTokens: 30, CostUSD: 3, Session: "ses_b"},
		{Day: today, Model: "m", InputTokens: 5, UnpricedTokens: 5}, // from before
	} {
		if err := mem.AddSpending(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	w := doReq(t, srv.Handler(), http.MethodGet, "/v1/spending", nil, nil)
	var r core.SpendingReport
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, g := range r.ByModel {
		got = append(got, fmt.Sprintf("%s/%s:%d", g.Name, g.Provider, g.Tokens))
	}
	if want := "m/home:50 m/work:10 m/:5"; strings.Join(got, " ") != want || r.Total.Tokens != 65 {
		t.Errorf("got %v of %d, want %s", got, r.Total.Tokens, want)
	}
}

// Card #470: the most expensive conversations by name, and one project alone.
func TestSpendingByConversationAndProject(t *testing.T) {
	srv, mem := newTestAPI(t)
	srv.ProjectKey = func(dir string) string { return strings.TrimSuffix(dir, "/worktree") }
	ctx, today := context.Background(), time.Now().Format(time.DateOnly)
	if err := mem.CreateSession(ctx, &core.Session{ID: "ses_named", Title: "Fix the login", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := mem.CreateSession(ctx, &core.Session{ID: "ses_plain", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for i, input := range []string{"Sort the notes by date", "and then print them"} {
		if err := mem.CreateTask(ctx, &core.Task{ID: fmt.Sprintf("tsk_%d", i), SessionID: "ses_plain", Input: input, CreatedAt: time.Now().Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(s core.Spending) {
		t.Helper()
		s.Day, s.Model = today, "m"
		if err := mem.AddSpending(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	add(core.Spending{Project: "/a", Session: "ses_named", InputTokens: 5, CostUSD: 1})
	add(core.Spending{Project: "/b", Session: "ses_gone", InputTokens: 9, UnpricedTokens: 9})
	for i := range core.MaxConversations {
		add(core.Spending{Project: "/b", Session: fmt.Sprintf("ses_%02d", i), InputTokens: 1, CostUSD: 0.5})
	}
	get := func(query string) (r core.SpendingReport, body string) {
		t.Helper()
		w := doReq(t, srv.Handler(), http.MethodGet, "/v1/spending"+query, nil, nil)
		if err := json.Unmarshal(w.Body.Bytes(), &r); w.Code != 200 || err != nil {
			t.Fatalf("%s: %d %v %s", query, w.Code, err, w.Body)
		}
		return r, w.Body.String()
	}
	r, body := get("")
	if c := r.ByConversation; len(c) != core.MaxConversations || c[0].Name != "Fix the login" || c[0].Deleted || c[0].SessionID != "ses_named" || *c[0].CostUSD != 1 || !c[1].Deleted {
		t.Errorf("%s", body)
	}
	r, body = get("?project=/a/worktree")
	if r.Project != "/a" || r.Total.Tokens != 5 || len(r.ByProject) != 1 || len(r.ByConversation) != 1 {
		t.Errorf("one project: %s", body)
	}
	add(core.Spending{Project: "/c", Session: "ses_c", InputTokens: 9, UnpricedTokens: 9})
	if r, body = get("?project=/c"); r.ByConversation[0].CostUSD != nil {
		t.Errorf("no price is no cost of 0: %s", body)
	}
	add(core.Spending{Project: "/d", Session: "ses_plain", InputTokens: 1})
	if r, body = get("?project=/d"); r.ByConversation[0].Name != "Sort the notes by date" {
		t.Errorf("without a title: %s", body)
	}
	if r, body = get("?project=/none"); !strings.Contains(body, `"by_conversation":[]`) || r.Total.Tokens != 0 {
		t.Errorf("a project without spending: %s", body)
	}
}

// Card #470: what /usage asks for, with 100,000 recorded turns. As a year of
// work: 20,000 conversations of 5 turns in 200 projects. As the worst case: no
// two turns on the same day in the same project, model and conversation.
func BenchmarkSpendingReport(b *testing.B) {
	for name, day := range map[string]func(turn int) int{"a year": func(i int) int { return i / 274 }, "worst": func(i int) int { return i % 365 }} {
		srv, mem := newTestAPI(b)
		ctx := context.Background()
		for i := range 100_000 {
			conversation := i / 5
			if name == "worst" {
				conversation = i % 20_000
			}
			if err := mem.AddSpending(ctx, core.Spending{Day: time.Now().AddDate(0, 0, -day(i)).Format(time.DateOnly),
				Project: fmt.Sprintf("/p%d", conversation%200), Model: fmt.Sprintf("m%d", conversation%5),
				Session: fmt.Sprintf("ses_%05d", conversation), InputTokens: 1000, OutputTokens: 100, CostUSD: 0.01}); err != nil {
				b.Fatal(err)
			}
		}
		h := srv.Handler()
		for _, days := range []string{"7", "all"} {
			b.Run(name+"/"+days, func(b *testing.B) {
				for b.Loop() {
					if w := doReq(b, h, http.MethodGet, "/v1/spending?days="+days, nil, nil); w.Code != 200 {
						b.Fatal(w.Body)
					}
				}
			})
		}
	}
}

// Card #488: with activity=1 the report has every day with a reply, whatever
// period and project the sums are of; a client can tell a server without it.
func TestSpendingActivity(t *testing.T) {
	srv, mem := newTestAPI(t)
	get := func(query string) string {
		t.Helper()
		w := doReq(t, srv.Handler(), http.MethodGet, "/v1/spending"+query, nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body)
		}
		return w.Body.String()
	}
	if body := get("?activity=1"); !strings.Contains(body, `"activity":[]`) {
		t.Errorf("empty: %s", body)
	}
	day := func(ago int) string { return time.Now().AddDate(0, 0, -ago).Format(time.DateOnly) }
	for _, s := range []core.Spending{
		{Day: day(0), Project: "/a", Model: "m", InputTokens: 100}, {Day: day(0), Project: "/b", Model: "n", OutputTokens: 5}, {Day: day(40), Project: "/a", Model: "m", CacheReadTokens: 7},
	} {
		if err := mem.AddSpending(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	if body := get(""); strings.Contains(body, `"activity"`) {
		t.Errorf("not asked for: %s", body)
	}
	for query, want := range map[string]string{
		"?activity=1":                     `"activity":[{"day":"` + day(40) + `","tokens":7},{"day":"` + day(0) + `","tokens":105}]`,
		"?activity=1&days=1&project=/a":   `"activity":[{"day":"` + day(40) + `","tokens":7},{"day":"` + day(0) + `","tokens":100}]`,
		"?activity=1&days=all&project=/b": `"activity":[{"day":"` + day(0) + `","tokens":5}]`,
	} {
		if body := get(query); !strings.Contains(body, want) {
			t.Errorf("%s: no %s in %s", query, want, body)
		}
	}
	var r core.SpendingReport
	if _ = json.Unmarshal([]byte(get("?activity=1&days=7")), &r); r.Total.Tokens != 105 {
		t.Errorf("the sums are of %d tokens", r.Total.Tokens)
	}
}
