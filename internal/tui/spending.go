package tui

// Spending per day, project and model (PRD-078): the lines of `onlybash
// usage`, and of /usage below the session's own figures.

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// spendingView is the report in the Usage and Stats tabs. With neither report nor err it
// is loading.
type spendingView struct {
	days   int
	here   bool // only this project
	report *core.SpendingReport
	err    error
}

type spendingMsg struct {
	days   int
	here   bool
	report *core.SpendingReport
	err    error
}

// spendingKeys choose the days shown; d and w are Claude Code's.
var spendingKeys = map[string]int{"d": 1, "w": 7, "m": 30, "a": -1}

const spendingHint = "d today · w 7 days · m 30 days · a all · p this project/all projects · r reload"

// loadSpending asks for the last days' report; 0 keeps the days shown. swap
// goes from all projects to this one and back.
func (m *model) loadSpending(days int, swap bool) tea.Cmd {
	here := false
	if m.spending != nil {
		here = m.spending.here
	}
	if days == 0 {
		days = 7
		if m.spending != nil {
			days = m.spending.days
		}
	}
	here = here != swap
	m.spending = &spendingView{days: days, here: here}
	c := m.opts.Client
	if c == nil {
		m.spending.err = errs.Errorf("there is no server to ask")
		return nil
	}
	project := ""
	if here {
		project = m.opts.Workspace
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r, err := c.Activity(ctx, days, project) // the Stats page shows it too
		return spendingMsg{days: days, here: here, report: r, err: err}
	}
}

func (m *model) showSpending(msg spendingMsg) {
	if m.spending != nil && m.spending.days == msg.days && m.spending.here == msg.here { // or another key was pressed since
		m.spending.report, m.spending.err = msg.report, msg.err
	}
}

func (m *model) spendingTab(width int) []string {
	v, st := m.spending, m.styles
	if v == nil {
		return nil
	}
	switch {
	case v.err != nil:
		out := []string{st.bold.Render("All conversations")}
		for _, l := range strings.Split(wrap("Could not read the spending. "+spendingName(m.errText(v.err, "/usage")), 76), "\n") {
			out = append(out, st.red.Render(l))
		}
		return out
	case v.report == nil:
		return []string{st.bold.Render("All conversations"), st.dim.Render("Adding up…")}
	}
	lines := SpendingLines(v.report, width)
	lines[0] = st.bold.Render(lines[0])
	return lines
}

// spendingHead says of what and since when a report is.
func spendingHead(r *core.SpendingReport) []string {
	period := fmt.Sprintf("the last %d days", r.Days)
	switch r.Days {
	case 0:
		period = "since the first day"
	case 1:
		period = "today"
	}
	if r.Project != "" {
		return []string{"This project, " + period, "  " + spendingName(homeShort(r.Project))}
	}
	return []string{"All conversations, " + period}
}

// SpendingLines is a report as plain text for a terminal of width columns.
func SpendingLines(r *core.SpendingReport, width int) []string {
	days := "By day"
	if r.Days == 0 {
		days = "By month"
	}
	out := spendingHead(r)
	if r.Total.Tokens == 0 {
		return append(out, "Nothing was spent.")
	}
	type section struct {
		title string
		rows  []core.SpendingGroup
	}
	groups := []section{{"", []core.SpendingGroup{r.Total}}, {days, r.ByDay}, {"By project", r.ByProject}, {"By model", r.ByModel}}
	if r.Project != "" {
		groups = slices.Delete(groups, 2, 3)
	}
	if len(r.ByConversation) > 0 {
		dear := section{title: "Most expensive conversations"}
		for _, c := range r.ByConversation {
			g := c.SpendingGroup
			switch {
			case c.Deleted:
				g.Name = "(deleted conversation)"
			case strings.TrimSpace(g.Name) == "":
				g.Name = c.SessionID
			}
			g.Name = strings.Join(strings.Fields(g.Name), " ")
			dear.rows = append(dear.rows, g)
		}
		groups = append(groups, dear)
	}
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
		case g.Provider != "":
			return spendingName(g.Name + " · " + g.Provider)
		}
		return spendingName(g.Name)
	}
	nameW, costW, most := 0, 0, 0.0
	for _, d := range r.ByDay {
		if d.CostUSD != nil {
			most = max(most, *d.CostUSD)
		}
	}
	for _, g := range groups {
		for _, row := range g.rows {
			costW = max(costW, len(spendingCost(row)))
		}
	}
	bars := width >= 70
	room := width - costW - len("    ") - len("123.4k tokens")
	if bars {
		room -= 11
	}
	room = min(48, max(16, room))
	fit := name
	name = func(title string, g core.SpendingGroup) string {
		n := fit(title, g)
		if w := lipgloss.Width(n); title == "By project" && w > room {
			return ansi.TruncateLeft(n, w-room+1, "…") // the end of a path tells it apart
		} else if of := " · " + spendingName(g.Provider); title == "By model" && g.Provider != "" && w > room && lipgloss.Width(of) <= room/2 {
			return ansi.Truncate(spendingName(g.Name), room-lipgloss.Width(of), "…") + of // so does the provider
		}
		return ansi.Truncate(n, room, "…")
	}
	for _, g := range groups {
		for _, row := range g.rows {
			nameW = max(nameW, lipgloss.Width(name(g.title, row)))
		}
	}
	for _, g := range groups {
		if g.title != "" {
			out = append(out, "", g.title)
		}
		for _, row := range g.rows {
			n, cost := name(g.title, row), spendingCost(row)
			line := "  " + n + strings.Repeat(" ", nameW-lipgloss.Width(n)+2) +
				cost + strings.Repeat(" ", costW-len(cost)+2) + humanTokens(row.Tokens) + " tokens"
			if bars && g.title == days && len(g.rows) > 1 && row.CostUSD != nil && *row.CostUSD > 0 {
				tok := humanTokens(row.Tokens)
				line += strings.Repeat(" ", max(0, 7-len(tok))+1) + strings.Repeat("▇", int(math.Ceil(10**row.CostUSD/most)))
			}
			out = append(out, line)
		}
	}
	out = append(out, "", "Estimated from token counts and the prices in effect at the time.", "Deleted conversations count.", "Runs with --no-session-persistence do not.")
	if r.Total.UnpricedTokens > 0 {
		out = append(out, "Price unknown: the model had no price; set modelPricing.")
	}
	return out
}

// spendingCost never shows a cost that is not known as 0.
func spendingCost(g core.SpendingGroup) string {
	switch {
	case g.CostUSD == nil:
		return "price unknown"
	case g.UnpricedTokens > 0:
		return fmt.Sprintf("$%.2f + price unknown", *g.CostUSD)
	}
	return Dollars(*g.CostUSD)
}

// Dollars is an amount for a person: one below a cent is not shown as nothing.
//
//go:noinline
func Dollars(usd float64) string {
	if usd > 0 && usd < 0.01 {
		return "<$0.01"
	}
	return fmt.Sprintf("$%.2f", usd)
}

// BudgetWarning words the budget.warning event.
func BudgetWarning(data map[string]any) string {
	num := func(key string) float64 { return eventNumber(data[key]) }
	const ends = "The turn ends when it is used up"
	percent := func(used, limit float64) int { return int(100*used/limit + 0.5) }
	if limit := num("max_tokens"); limit > 0 {
		used := num("used_tokens")
		return fmt.Sprintf("%s of this turn's %s tokens are used (%d%%). %s", humanTokens(int64(used)), humanTokens(int64(limit)), percent(used, limit), ends)
	}
	if limit := num("max_runtime"); limit > 0 {
		used := num("elapsed_sec")
		of := func(sec float64) string { return shortDuration(time.Duration(sec) * time.Second) }
		return fmt.Sprintf("%s of this turn's %s are over (%d%%). %s", of(used), of(limit), percent(used, limit), ends)
	}
	used, limit := num("used_cost"), num("max_cost")
	whose, then := "this turn's", ends
	if data["session"] == true {
		whose, then = "this conversation's", "It ends there; the setting defaultSessionBudgetUsd raises it"
	}
	return fmt.Sprintf("%s of %s %s budget is spent (%d%%). %s", Dollars(used), whose, runtime.LimitText(limit), percent(used, limit), then)
}

// addLostTurn counts a turn that failed or was stopped for the session: its
// replies are paid for.
func (m *model) addLostTurn(ev *core.Event) {
	usd, _ := ev.Data["cost_usd"].(float64)
	tokens, _ := ev.Data["tokens"].(float64)
	m.sessCost += usd
	m.sessTokens += int64(tokens)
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
//
//go:noinline
func spendingName(s string) string {
	return strings.Map(func(r rune) rune {
		if strconv.IsPrint(r) {
			return r
		}
		return '?'
	}, s)
}
