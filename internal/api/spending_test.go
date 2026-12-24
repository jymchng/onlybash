package api

import (
	"context"
	"encoding/json"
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
