package tui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func activityReport(to string, days ...core.DayTokens) *core.SpendingReport {
	r := &core.SpendingReport{To: to, Days: 30, Activity: append([]core.DayTokens{}, days...)}
	for _, d := range days {
		r.Total.Tokens += d.Tokens
		r.ByDay = append(r.ByDay, core.SpendingGroup{Name: d.Day, Tokens: d.Tokens})
	}
	return r
}

// Card #488: days in a row, over the end of a year and over the days on which
// the clocks change.
func TestStreaks(t *testing.T) {
	was := time.Local
	defer func() { time.Local = was }()
	for _, zone := range []string{"Europe/Berlin", "America/New_York", "Pacific/Apia"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Skip(err)
		}
		time.Local = loc
		for name, c := range map[string]struct {
			today            string
			days             string
			longest, current int
		}{
			"none":                    {"2026-12-28", "", 0, 0},
			"today":                   {"2026-12-28", "2026-12-28", 1, 1},
			"not yet today":           {"2026-12-28", "2026-12-26 2026-12-27", 2, 2},
			"over":                    {"2026-12-28", "2026-12-24 2026-12-25 2026-12-26", 3, 0},
			"a new year":              {"2027-01-02", "2026-12-20 2026-12-30 2026-12-31 2027-01-01 2027-01-02", 4, 4},
			"spring, 23 hours":        {"2026-03-30", "2026-03-28 2026-03-29 2026-03-30", 3, 3},
			"autumn, 25 hours":        {"2026-10-26", "2026-10-24 2026-10-25 2026-10-26", 3, 3},
			"spring in America":       {"2026-03-09", "2026-03-07 2026-03-08 2026-03-09", 3, 3},
			"the longest one is past": {"2026-12-28", "2026-12-01 2026-12-02 2026-12-03 2026-12-28", 3, 1},
		} {
			var days []core.DayTokens
			for _, d := range strings.Fields(c.days) {
				days = append(days, core.DayTokens{Day: d, Tokens: 1})
			}
			if longest, current := streaks(days, c.today); longest != c.longest || current != c.current {
				t.Errorf("%s, %s: %d and %d, want %d and %d", zone, name, longest, current, c.longest, c.current)
			}
		}
	}
}

// The map has weekdays as rows, today in the last column, and fewer weeks in a
// narrow window; no row is wider than the room there is.
func TestActivityMap(t *testing.T) {
	days := []core.DayTokens{{Day: "2025-01-01", Tokens: 9}, {Day: "2026-12-21", Tokens: 10}, {Day: "2026-12-27", Tokens: 200}, {Day: "2026-12-28", Tokens: 3000}, {Day: "2026-12-26", Tokens: 40000}}
	wide, narrow := activityMap(days, "2026-12-28", 96), activityMap(days, "2026-12-28", 56)
	for width, rows := range map[int][]string{96: wide, 56: narrow} {
		if len(rows) != 9 { // the months, seven days, what the signs mean
			t.Fatalf("%d rows:\n%s", len(rows), strings.Join(rows, "\n"))
		}
		for i, name := range []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"} {
			if !strings.HasPrefix(rows[i+1], name) {
				t.Errorf("row %d is %q", i+1, rows[i+1])
			}
		}
		if mon := []rune(rows[1]); mon[len(mon)-1] != '▓' || mon[len(mon)-3] != '░' {
			t.Errorf("Monday, today: %q", rows[1])
		}
		if sat := strings.TrimRight(rows[6], " "); !strings.HasSuffix(sat, "█") {
			t.Errorf("Saturday: %q", rows[6])
		}
		if tue := rows[2]; !strings.HasSuffix(strings.TrimRight(tue, " "), "·") || lipgloss.Width(strings.TrimRight(tue, " ")) != lipgloss.Width(rows[1])-2 {
			t.Errorf("tomorrow is shown: %q", tue)
		}
		if !strings.Contains(rows[0], "Dec") {
			t.Errorf("months: %q", rows[0])
		}
		for _, r := range rows {
			if lipgloss.Width(r) > width {
				t.Errorf("%d columns in %d: %q", lipgloss.Width(r), width, r)
			}
		}
	}
	if len(narrow[1]) >= len(wide[1]) {
		t.Error("the narrow window has as many weeks")
	}
}

func TestStatsPage(t *testing.T) {
	prev := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(prev)
	lipgloss.SetColorProfile(termenv.ANSI256)
	var report *core.SpendingReport
	asked := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RequestURI()
		_ = json.NewEncoder(w).Encode(report)
	}))
	defer srv.Close()
	o := plainOpts()
	o.Plain, o.Client = false, client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 60
	m.sessTools = map[string]int{"bash": 3}
	page := func() string { return stripANSI(m.renderInfoSheet(m.width)) }
	finish := func(cmd tea.Cmd) {
		t.Helper()
		if cmd == nil {
			t.Fatal("nothing was asked")
		}
		m.showSpending(cmd().(spendingMsg))
	}
	sees := func(want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(page(), w) {
				t.Errorf("no %q in:\n%s", w, page())
			}
		}
	}
	report = activityReport("2026-12-28", core.DayTokens{Day: "2026-12-24", Tokens: 100}, core.DayTokens{Day: "2026-12-27", Tokens: 2000}, core.DayTokens{Day: "2026-12-28", Tokens: 900})
	report.Days = 7
	report.ByModel = []core.SpendingGroup{{Name: "dear", Tokens: 750}, {Name: "liked\x1b[2J", Provider: "a", Tokens: 1550}, {Name: "liked\x1b[2J", Provider: "b", Tokens: 700}}
	if m.runCommand("/stats", "") == nil {
		t.Fatal("nothing was asked")
	}
	sees("Adding up…", "Tool calls this session")
	finish(m.loadSpending(0, false))
	if !strings.Contains(asked, "days=7") || !strings.Contains(asked, "activity=1") {
		t.Error(asked)
	}
	sees("All conversations, the last 7 days", "Mon ", "█", "Active days", "3 of 7", "Longest streak", "2 days", "Current streak", "Most active day", "2026-12-27", "2.0k tokens",
		"Favourite model", "liked?[2J", "75%", "dear", "25%", "Tool calls this session", "d today")
	report.Days = 30
	finish(m.handleInfoKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}}))
	sees("the last 30 days", "3 of 30")
	if m.handleInfoKey(tea.KeyMsg{Type: tea.KeyLeft}) != nil { // to Usage, which has the same report
		t.Error("asked again")
	}
	sees("Context window", "the last 30 days")
	m.handleInfoKey(tea.KeyMsg{Type: tea.KeyRight})

	m.width = 60
	for _, l := range strings.Split(page(), "\n") {
		if lipgloss.Width(l) > 60 && !strings.Contains(l, "esc to close") { // the keys wrap later, wrapBottom
			t.Errorf("too wide: %q", l)
		}
	}
	m.width = 100
	lipgloss.SetColorProfile(termenv.Ascii) // no colours: words and numbers
	if s := page(); strings.ContainsAny(s, "░▒▓█·") && strings.Contains(s, "Mon ") || !strings.Contains(s, "Week of 2026-12-28: 1 active day, 900 tokens") || !strings.Contains(s, "Week of 2026-12-21: 2 active days, 2.1k tokens") {
		t.Errorf("without colours:\n%s", s)
	}
	lipgloss.SetColorProfile(termenv.ANSI256)

	report = activityReport("2026-12-28")
	finish(m.loadSpending(0, false))
	sees("No activity yet", "Tool calls this session")
	if s := page(); strings.Contains(s, "Longest") || strings.Contains(s, "Mon ") {
		t.Errorf("more than a sentence:\n%s", s)
	}
	report.Activity = nil // an older server
	finish(m.loadSpending(0, false))
	sees("too old", "onlybash restart", "Tool calls this session")
	m.spending.report, m.spending.err = nil, errors.New("disk gone")
	sees("disk gone", "Tool calls this session")
}
