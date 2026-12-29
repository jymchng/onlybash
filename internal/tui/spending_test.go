package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Card #483: the same model at two providers is two lines, in 60 columns too.
func TestSpendingLinesNameTheProvider(t *testing.T) {
	t.Parallel()
	usd := func(v float64) *float64 { return &v }
	long := "a-vendor/a-model-with-a-long-name-20261224"
	r := &core.SpendingReport{Days: 7, Total: core.SpendingGroup{Tokens: 40, CostUSD: usd(6)}, ByModel: []core.SpendingGroup{
		{Name: long, Provider: "openrouter", Tokens: 10, CostUSD: usd(3)}, {Name: long, Provider: "work", Tokens: 10, CostUSD: usd(2)}, {Name: "old", Tokens: 20, CostUSD: usd(1)}}}
	for width, want := range map[int][]string{100: {"a-vendor/a-model-with-a-long-name-… · openrouter", "… · work", "old  "}, 60: {"… · openrouter", "… · work", "old  "}} {
		lines := SpendingLines(r, width)
		text := strings.Join(lines, "\n")
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%d columns: no %q in\n%s", width, w, text)
			}
		}
		for _, l := range lines {
			if lipgloss.Width(l) > width && strings.Contains(l, "tokens") && !strings.Contains(l, "Estimated") {
				t.Errorf("%d columns: %q", width, l)
			}
		}
	}
}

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
	if asked != "/v1/spending?days=7&activity=1" {
		t.Error(asked)
	}

	usd := func(v float64) *float64 { return &v }
	report = core.SpendingReport{Days: 1, Total: core.SpendingGroup{Tokens: 1500, CostUSD: usd(1.5), UnpricedTokens: 500},
		ByDay:     []core.SpendingGroup{{Name: "2026-12-23", Tokens: 1500, CostUSD: usd(1.5), UnpricedTokens: 500}},
		ByProject: []core.SpendingGroup{{Name: "/work/a\x1b[2J", Tokens: 1000, CostUSD: usd(1.5)}, {Tokens: 500, UnpricedTokens: 500}},
		ByModel:   []core.SpendingGroup{{Name: "big", Tokens: 900, CostUSD: usd(1.496)}, {Name: "small", Tokens: 100, CostUSD: usd(0.004)}, {Name: "new", Tokens: 500, UnpricedTokens: 500}}}
	finish(press(rune1('d')))
	sees("All conversations, today", "$1.50 + price unknown", "1.5k tokens", "/work/a", "(no project)", "<$0.01", "Deleted conversations count", "--no-session-persistence do not", "modelPricing")
	m.width, m.height = 60, 24 // the list is longer than the window: its keys show all the same
	if text := strings.Join(strings.Fields(stripANSI(m.renderInfoSheet(60))), " "); !strings.Contains(text, "more") || !strings.Contains(text, "d today · w 7 days · m 30 days · a all · p this project/all projects · r reload") {
		t.Errorf("the keys are out of sight:\n%s", text)
	}
	m.width, m.height = 100, 60
	for _, l := range strings.Split(stripANSI(m.renderInfoSheet(100)), "\n") {
		if strings.Contains(l, "new ") && (strings.Contains(l, "$") || !strings.Contains(l, "price unknown")) {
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
	if asked != "/v1/spending?days=30&activity=1" {
		t.Error("reload asks for the days shown:", asked)
	}
}

// Card #358: all days are shown by month, with a bar for what each cost; and
// what a warning and a small amount say.
func TestSpendingOfAllDays(t *testing.T) {
	t.Parallel()
	usd := func(v float64) *float64 { return &v }
	text := strings.Join(SpendingLines(&core.SpendingReport{Total: core.SpendingGroup{Tokens: 30, CostUSD: usd(12)},
		ByDay: []core.SpendingGroup{{Name: "2026-12", Tokens: 20, CostUSD: usd(10)}, {Name: "2026-11", Tokens: 5, CostUSD: usd(2)}, {Name: "2026-10", Tokens: 5, UnpricedTokens: 5}}}, 100), "\n")
	for _, want := range []string{"All conversations, since the first day", "By month", "2026-12  $10.00         20 tokens      " + strings.Repeat("▇", 10) + "\n", "2026-11  $2.00          5 tokens       ▇▇\n", "2026-10  price unknown  5 tokens\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	m := agentModel()
	m = update(t, m, eventMsg{ev: &core.Event{Type: "budget.warning", Data: map[string]any{"used_cost": 4.1, "max_cost": 5.0, "session": true}}})
	if out := stripANSI(strings.Join(m.history, "")); !strings.Contains(out, "⚠ $4.10 of this conversation's $5.00 budget is spent (82%)") {
		t.Errorf("warning: %q", out)
	}
	for want, data := range map[string]map[string]any{
		"⚠ 8.5k of this turn's 10.0k tokens are used (85%). The turn ends when it is used up": {"used_tokens": 8500.0, "max_tokens": 10000.0},
		"⚠ 8m 0s of this turn's 10m 0s are over (80%). The turn ends when it is used up":      {"elapsed_sec": int64(480), "max_runtime": 600},
	} {
		if m = update(t, m, eventMsg{ev: &core.Event{Type: "budget.warning", Data: data}}); !strings.Contains(stripANSI(strings.Join(m.history, "")), want) {
			t.Errorf("no %q in %q", want, m.history)
		}
	}
	for _, kind := range []string{"task.failed", "task.cancelled"} {
		m = update(t, m, eventMsg{ev: &core.Event{Type: kind, Data: map[string]any{"error": "budget exceeded", "cost_usd": 1.5, "tokens": 10.0}}})
	}
	if m.sessCost != 3 || m.sessTokens != 20 {
		t.Errorf("turns that did not complete are paid for: $%v, %d tokens", m.sessCost, m.sessTokens)
	}
	if got := RenderCost(&Options{Plain: true}, "Brewed", 0, 5, 0.004); !strings.Contains(got, " · <$0.01") {
		t.Errorf("a cost below a cent: %q", got)
	}
}

// Card #470: which conversations cost most, and this project alone.
func TestSpendingOfConversationsAndProject(t *testing.T) {
	usd := func(v float64) *float64 { return &v }
	long := "Move the whole of the billing service to the new queue \x1b[2Jand write the tests"
	report := core.SpendingReport{Days: 7, Total: core.SpendingGroup{Tokens: 30, CostUSD: usd(3)},
		ByDay:     []core.SpendingGroup{{Name: "2026-12-23", Tokens: 20, CostUSD: usd(2)}, {Name: "2026-12-22", Tokens: 10, CostUSD: usd(1)}},
		ByProject: []core.SpendingGroup{{Name: "/a/very/long/path/to/the/folder/of/a/project/billing", Tokens: 30, CostUSD: usd(3)}},
		ByConversation: []core.ConversationSpending{
			{SessionID: "ses_1", SpendingGroup: core.SpendingGroup{Name: long, Tokens: 20, CostUSD: usd(2)}},
			{SessionID: "ses_2", SpendingGroup: core.SpendingGroup{Tokens: 5, CostUSD: usd(1)}},
			{SessionID: "ses_3", Deleted: true, SpendingGroup: core.SpendingGroup{Tokens: 5, UnpricedTokens: 5}}}}
	for _, width := range []int{56, 96} {
		lines := SpendingLines(&report, width)
		text := strings.Join(lines, "\n")
		for _, want := range []string{"Most expensive conversations", "Move the whole", "ses_2 ", "(deleted", "…", "/billing "} {
			if !strings.Contains(text, want) {
				t.Errorf("%d columns: no %q in:\n%s", width, want, text)
			}
		}
		if strings.Contains(text, "\x1b") {
			t.Errorf("a control sequence reached the screen: %q", text)
		}
		for _, l := range lines {
			if strings.HasPrefix(l, "  ") && lipgloss.Width(l) > width {
				t.Errorf("%d columns: %q has %d", width, l, lipgloss.Width(l))
			}
		}
	}

	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Query().Get("days")+" "+r.URL.Query().Get("project"))
		_ = json.NewEncoder(w).Encode(report)
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client, o.Workspace = client.New(srv.URL), "/work/a b"
	m := newModel(o)
	m.width, m.height = 100, 60
	m.openInfo("Usage")
	m.showSpending(m.loadSpending(0, false)().(spendingMsg))
	press := func(r rune) spendingMsg {
		t.Helper()
		return m.handleInfoKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})().(spendingMsg)
	}
	m.showSpending(press('p')) // this daemon does not know projects
	if text := stripANSI(m.renderInfoSheet(100)); !strings.Contains(text, "onlybash restart") {
		t.Errorf("figures of all projects pass for this one's:\n%s", text)
	}
	report.Project = "/work/a b"
	m.showSpending(press('d'))
	if text := stripANSI(m.renderInfoSheet(100)); !strings.Contains(text, "This project, ") || !strings.Contains(text, "/work/a b") || strings.Contains(text, "By project") {
		t.Errorf("this project:\n%s", text)
	}
	press('p')
	if got := strings.Join(asked, "|"); got != "7 |7 /work/a b|1 /work/a b|1 " {
		t.Errorf("asked %q", got)
	}
}
