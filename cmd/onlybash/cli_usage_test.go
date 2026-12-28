package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestUsageCommand(t *testing.T) {
	report, asked, project := core.SpendingReport{Days: 3}, false, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = asked || r.URL.RequestURI() == "/v1/spending?days=all"
		project = r.URL.Query().Get("project")
		if r.URL.RequestURI() != "/v1/spending?days=3" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(report)
	}))
	defer srv.Close()
	code, out, _ := run("usage", "--server", srv.URL, "--days", "3")
	if code != exitOK || !strings.Contains(out, "the last 3 days\nNothing was spent.") {
		t.Errorf("empty: %d %s", code, out)
	}
	report.Total = core.SpendingGroup{Tokens: 10, UnpricedTokens: 10}
	report.ByModel = []core.SpendingGroup{{Name: "m", Tokens: 10, UnpricedTokens: 10}}
	if code, out, _ = run("usage", "--server", srv.URL, "--days", "3"); code != exitOK || !strings.Contains(out, "price unknown") || strings.Contains(out, "$0") {
		t.Errorf("%d %s", code, out)
	}
	code, out, _ = run("--server", srv.URL, "--json", "usage", "--days", "3")
	var got core.SpendingReport
	if err := json.Unmarshal([]byte(out), &got); code != exitOK || err != nil || got.Total.Tokens != 10 || !strings.Contains(out, `"cost_usd": null`) {
		t.Errorf("json: %d %v %s", code, err, out)
	}
	if code, _, errOut := run("usage", "--server", srv.URL); code != exitError || !strings.Contains(errOut, "onlybash restart") {
		t.Errorf("an older daemon: %d %s", code, errOut)
	}
	if code, _, errOut := run("usage", "--server", srv.URL, "--all"); code != exitError || !asked {
		t.Errorf("--all: %d %s", code, errOut)
	}
	if code, _, errOut := run("usage", "--server", srv.URL, "--project", "."); code != exitError || !filepath.IsAbs(project) {
		t.Errorf("--project: %d %s, asked for %q", code, errOut, project)
	}
	for _, args := range [][]string{{"usage", "--days", "0"}, {"usage", "x"}} {
		if code, _, _ := run(args...); code != exitUsage {
			t.Errorf("%v: %d", args, code)
		}
	}
}
