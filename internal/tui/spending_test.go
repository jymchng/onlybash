package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func TestUsageSheetSpending(t *testing.T) {
	report, status, asked := core.SpendingReport{}, http.StatusOK, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RequestURI()
		w.WriteHeader(status)
		if status == http.StatusOK {
			_ = json.NewEncoder(w).Encode(report)
			return
		}
		_, _ = w.Write([]byte(`{"error":{"code":"internal","message":"disk\u001b[2J gone"}}`))
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 60
	m.openInfo("Stats")
	press := func(key tea.KeyMsg) tea.Cmd { t.Helper(); return m.handleInfoKey(key) }
	finish := func(cmd tea.Cmd) {
		t.Helper()
		if cmd == nil {
			t.Fatal("nothing was asked")
		}
		m.showSpending(cmd().(spendingMsg))
	}
	sees := func(want ...string) {
		t.Helper()
		text := m.renderInfoSheet(100)
		for _, w := range want {
			if !strings.Contains(stripANSI(text), w) {
				t.Errorf("no %q in:\n%s", w, stripANSI(text))
			}
		}
		if strings.Contains(text, "\x1b[2J") {
			t.Error("a control sequence reached the screen")
		}
	}
	rune1 := func(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

	report = core.SpendingReport{Days: 7}
	cmd := press(tea.KeyMsg{Type: tea.KeyLeft}) // to Usage
	sees("Adding up…")
	finish(cmd)
	sees("All conversations, the last 7 days", "Nothing was spent.", "d today")
	if asked != "/v1/spending?days=7" {
		t.Error(asked)
	}

	usd := func(v float64) *float64 { return &v }
	report = core.SpendingReport{Days: 1, Total: core.SpendingGroup{Tokens: 1500, CostUSD: usd(1.5), UnpricedTokens: 500},
		ByDay:     []core.SpendingGroup{{Name: "2026-12-23", Tokens: 1500, CostUSD: usd(1.5), UnpricedTokens: 500}},
		ByProject: []core.SpendingGroup{{Name: "/work/a\x1b[2J", Tokens: 1000, CostUSD: usd(1.5)}, {Tokens: 500, UnpricedTokens: 500}},
		ByModel:   []core.SpendingGroup{{Name: "big", Tokens: 900, CostUSD: usd(1.496)}, {Name: "small", Tokens: 100, CostUSD: usd(0.004)}, {Name: "new", Tokens: 500, UnpricedTokens: 500}}}
	finish(press(rune1('d')))
	sees("All conversations, today", "$1.50 + unknown", "1.5k tokens", "/work/a", "(no project)", "<$0.01", "Deleted conversations count", "--no-session-persistence do not", "modelPricing")
	m.width, m.height = 60, 24 // the list is longer than the window: its keys show all the same
	if text := strings.Join(strings.Fields(stripANSI(m.renderInfoSheet(60))), " "); !strings.Contains(text, "more") || !strings.Contains(text, "d today · w 7 days · m 30 days · r reload") {
		t.Errorf("the keys are out of sight:\n%s", text)
	}
	m.width, m.height = 100, 60
	for _, l := range strings.Split(stripANSI(m.renderInfoSheet(100)), "\n") {
		if strings.Contains(l, "new ") && (strings.Contains(l, "$") || !strings.Contains(l, "unknown")) {
			t.Errorf("a model without a price: %q", l)
		}
	}

	// An answer for days nobody looks at any more is dropped.
	late := press(rune1('w'))
	last := press(rune1('m'))
	finish(late)
	sees("Adding up…")
	status = http.StatusInternalServerError
	finish(last)
	sees("Could not read the spending", "r reload")
	status = http.StatusNotFound
	finish(press(rune1('r')))
	sees("onlybash restart")
	if asked != "/v1/spending?days=30" {
		t.Error("reload asks for the days shown:", asked)
	}
}
