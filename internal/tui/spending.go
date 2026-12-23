package tui

// Spending per day, project and model (PRD-078): the lines of `onlybash
// usage`, and of /usage below the session's own figures.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/core"
)

// spendingView is the report in the Usage tab. With neither report nor err it
// is loading.
type spendingView struct {
	days   int
	report *core.SpendingReport
	err    error
}

type spendingMsg struct {
	days   int
	report *core.SpendingReport
	err    error
}

// spendingKeys choose the days shown; d and w are Claude Code's.
var spendingKeys = map[string]int{"d": 1, "w": 7, "m": 30}

// loadSpending asks for the last days' report; 0 keeps the days shown.
func (m *model) loadSpending(days int) tea.Cmd {
	if days == 0 {
		days = 7
		if m.spending != nil {
			days = m.spending.days
		}
	}
	m.spending = &spendingView{days: days}
	c := m.opts.Client
	if c == nil {
		m.spending.err = fmt.Errorf("there is no server to ask")
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r, err := c.Spending(ctx, days)
		return spendingMsg{days: days, report: r, err: err}
	}
}

func (m *model) showSpending(msg spendingMsg) {
	if m.spending != nil && m.spending.days == msg.days { // or another key was pressed since
		m.spending.report, m.spending.err = msg.report, msg.err
	}
}

func (m *model) spendingTab() []string {
	v, st := m.spending, m.styles
	if v == nil {
		return nil
	}
	hint := st.dim.Render("d today · w 7 days · m 30 days · r reload")
	switch {
	case v.err != nil:
		out := []string{st.bold.Render("All conversations")}
		for _, l := range strings.Split(wrap("Could not read the spending. "+spendingName(m.errText(v.err, "/usage")), 76), "\n") {
			out = append(out, st.red.Render(l))
		}
		return append(out, hint)
	case v.report == nil:
		return []string{st.bold.Render("All conversations"), st.dim.Render("Adding up…"), hint}
	}
	lines := SpendingLines(v.report)
	lines[0] = st.bold.Render(lines[0])
	return append(lines, "", hint)
}

// SpendingLines is a report as plain text.
func SpendingLines(r *core.SpendingReport) []string {
	period := fmt.Sprintf("the last %d days", r.Days)
	if r.Days == 1 {
		period = "today"
	}
	out := []string{"All conversations, " + period}
	if r.Total.Tokens == 0 {
		return append(out, "Nothing was spent.")
	}
	groups := []struct {
		title string
		rows  []core.SpendingGroup
	}{{"", []core.SpendingGroup{r.Total}}, {"By day", r.ByDay}, {"By project", r.ByProject}, {"By model", r.ByModel}}
	name := func(title string, g core.SpendingGroup) string {
		switch {
		case title == "":
			return "Total"
		case g.Name == "" && title == "By project":
			return "(no project)"
		case g.Name == "":
			return "(unknown)"
		case title == "By project":
			return spendingName(homeShort(g.Name))
		}
		return spendingName(g.Name)
	}
	nameW, costW := 0, 0
	for _, g := range groups {
		for _, row := range g.rows {
			nameW = max(nameW, lipgloss.Width(name(g.title, row)))
			costW = max(costW, len(spendingCost(row)))
		}
	}
	for _, g := range groups {
		if g.title != "" {
			out = append(out, "", g.title)
		}
		for _, row := range g.rows {
			n, cost := name(g.title, row), spendingCost(row)
			out = append(out, "  "+n+strings.Repeat(" ", nameW-lipgloss.Width(n)+2)+
				cost+strings.Repeat(" ", costW-len(cost)+2)+humanTokens(row.Tokens)+" tokens")
		}
	}
	out = append(out, "", "Estimated from token counts and the prices in effect at the time.", "Deleted conversations count.", "Runs with --no-session-persistence do not.")
	if r.Total.UnpricedTokens > 0 {
		out = append(out, "Unknown: the model had no price; set modelPricing.")
	}
	return out
}

// spendingCost never shows a cost that is not known as 0.
func spendingCost(g core.SpendingGroup) string {
	switch {
	case g.CostUSD == nil:
		return "unknown"
	case g.UnpricedTokens > 0:
		return fmt.Sprintf("$%.2f + unknown", *g.CostUSD)
	case *g.CostUSD > 0 && *g.CostUSD < 0.01:
		return "<$0.01"
	}
	return fmt.Sprintf("$%.2f", *g.CostUSD)
}

// homeShort writes the home folder as ~.
func homeShort(dir string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return dir
	}
	if rel, err := filepath.Rel(home, dir); err == nil && filepath.IsLocal(rel) {
		return filepath.Join("~", rel)
	}
	return dir
}

// spendingName is s without characters that could disturb the terminal.
func spendingName(s string) string {
	return strings.Map(func(r rune) rune {
		if strconv.IsPrint(r) {
			return r
		}
		return '?'
	}, s)
}
