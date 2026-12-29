package tui

// The activity on the Stats page (/stats), after Claude Code's changelog: a map
// of the active days, streaks, the most active day and the favourite model.
// It is read from the book of spending (PRD-078), never from transcripts, so
// subagents and workflows count and deleted conversations too.

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

const (
	mapWeeks   = 53 // a year
	wordWeeks  = 12 // listed where the map is words
	modelsMost = 5  // listed by their tokens
)

// dayAt is a day as a time at which a day has 24 hours: in UTC no clock
// changes.
func dayAt(day string) time.Time {
	t, _ := time.Parse(time.DateOnly, day)
	return t
}

func dayName(t time.Time) string { return t.Format(time.DateOnly) }

// monday is the first day of the week of t.
func monday(t time.Time) time.Time { return t.AddDate(0, 0, -(int(t.Weekday())+6)%7) }

// streaks are the most active days in a row, and those that go on until today
// or, while today has none yet, until yesterday.
func streaks(days []core.DayTokens, today string) (longest, current int) {
	active := map[string]bool{}
	for _, d := range days {
		active[d.Day] = d.Tokens > 0
	}
	back := func(from time.Time) (n int) {
		for active[dayName(from.AddDate(0, 0, -n))] {
			n++
		}
		return n
	}
	for _, d := range days {
		if at := dayAt(d.Day); !active[dayName(at.AddDate(0, 0, 1))] {
			longest = max(longest, back(at))
		}
	}
	now := dayAt(today)
	if !active[today] {
		now = now.AddDate(0, 0, -1)
	}
	return longest, back(now)
}

// activityMap draws the last weeks, as many as width has room for: the months,
// a row for each day of the week, and what the signs mean.
func activityMap(days []core.DayTokens, today string, width int) []string {
	weeks := min(mapWeeks, max(1, (width-3)/2))
	now := dayAt(today)
	first := monday(now).AddDate(0, 0, -7*(weeks-1))
	tokens := map[string]int64{}
	var amounts []int64
	for _, d := range days {
		if at := dayAt(d.Day); d.Tokens > 0 && !at.Before(first) && !at.After(now) {
			tokens[d.Day] = d.Tokens
			amounts = append(amounts, d.Tokens)
		}
	}
	slices.Sort(amounts)
	signs := []rune("·░▒▓█") // none, and the quarters of the active days
	sign := func(n int64) rune {
		if n == 0 {
			return signs[0]
		}
		upTo := sort.Search(len(amounts), func(i int) bool { return amounts[i] > n })
		return signs[(upTo*4+len(amounts)-1)/len(amounts)]
	}
	months := []rune(strings.Repeat(" ", 3+2*weeks))
	for i, free, was := 0, 0, time.Month(0); i < weeks; i++ {
		at := first.AddDate(0, 0, 7*i)
		if at.Month() == was {
			continue
		}
		was = at.Month()
		if from := 4 + 2*i; from >= free && from+3 <= len(months) && at.AddDate(0, 0, 7).Month() == was {
			copy(months[from:], []rune(i18n.Month(at.Month())))
			free = from + 4
		}
	}
	out := []string{strings.TrimRight(string(months), " ")}
	for day := range 7 {
		row := []rune(fmt.Sprintf("%-3s", i18n.Weekday(first.AddDate(0, 0, day).Weekday())))
		for i := range weeks {
			at := first.AddDate(0, 0, 7*i+day)
			if at.After(now) {
				break
			}
			row = append(row, ' ', sign(tokens[dayName(at)]))
		}
		out = append(out, string(row))
	}
	return append(out, "    "+i18n.T("Less")+" "+string(signs[0])+" ░ ▒ ▓ "+string(signs[4])+" "+i18n.T("More"))
}

// activityWords is the map for a screen reader and a terminal without colours:
// the last weeks that had activity, the newest first.
func activityWords(days []core.DayTokens, today string) []string {
	type week struct {
		days   int
		tokens int64
	}
	weeks := map[string]week{}
	for _, d := range days {
		k := dayName(monday(dayAt(d.Day)))
		w := weeks[k]
		w.days++
		w.tokens += d.Tokens
		weeks[k] = w
	}
	var out []string
	for i, at := 0, monday(dayAt(today)); i < mapWeeks && len(out) < wordWeeks; i++ {
		k := dayName(at.AddDate(0, 0, -7*i))
		if w := weeks[k]; w.days > 0 {
			out = append(out, i18n.F("Week of %s: %s, %s tokens", k, i18n.N(w.days, "%d active day", "%d active days"), humanTokens(w.tokens)))
		}
	}
	return out
}

// activityLines is the page above the tool calls of this conversation.
func (m *model) activityLines(width int) []string {
	v, st := m.spending, m.styles
	if v == nil {
		return nil
	}
	if v.err != nil || v.report == nil {
		return append(m.spendingTab(width), "")
	}
	r := v.report
	out := spendingHead(r)
	out[0] = st.bold.Render(out[0])
	switch {
	case r.Activity == nil:
		return append(out, wrap(i18n.T("The running daemon is too old to say on which days you were active; run: onlybash restart"), width), "")
	case len(r.Activity) == 0:
		return append(out, i18n.T("No activity yet: the first answer of a model begins it."), "")
	}
	out = append(out, "")
	if m.opts.Plain || m.opts.ScreenReader != "" || lipgloss.ColorProfile() == termenv.Ascii {
		out = append(out, activityWords(r.Activity, r.To)...)
	} else {
		for _, row := range activityMap(r.Activity, r.To, width) {
			out = append(out, st.accent.Render(row))
		}
	}
	active, most := 0, core.DayTokens{}
	for _, d := range r.Activity {
		if d.Day >= r.From {
			active++
			if d.Tokens >= most.Tokens {
				most = d
			}
		}
	}
	of := i18n.N(active, "%d day", "%d days")
	if r.Days > 0 {
		of = i18n.F("%d of %d", active, r.Days)
	}
	longest, current := streaks(r.Activity, r.To)
	rows := [][2]string{{i18n.T("Active days"), of}, {i18n.T("Longest streak"), i18n.N(longest, "%d day", "%d days")}, {i18n.T("Current streak"), i18n.N(current, "%d day", "%d days")}}
	var models []core.SpendingGroup // one for each model, whichever provider it came from
	for _, g := range r.ByModel {
		if i := slices.IndexFunc(models, func(m core.SpendingGroup) bool { return m.Name == g.Name }); i >= 0 {
			models[i].Tokens += g.Tokens
		} else {
			models = append(models, g)
		}
	}
	sort.SliceStable(models, func(i, j int) bool { return models[i].Tokens > models[j].Tokens })
	name := func(g core.SpendingGroup) string {
		if g.Name == "" {
			return i18n.T("(unknown)")
		}
		return spendingName(g.Name)
	}
	if active > 0 {
		rows = append(rows, [2]string{i18n.T("Most active day"), most.Day + " · " + i18n.F("%s tokens", humanTokens(most.Tokens))})
	}
	if len(models) > 0 && models[0].Tokens > 0 {
		rows = append(rows, [2]string{i18n.T("Favourite model"), name(models[0])})
	}
	out = append(append(out, ""), m.kvRows(rows)...)
	if len(models) == 0 || r.Total.Tokens <= 0 {
		return append(out, "")
	}
	out = append(out, "", st.bold.Render(i18n.T("Tokens by model")))
	rows = nil
	for _, g := range models[:min(modelsMost, len(models))] {
		rows = append(rows, [2]string{name(g), i18n.F("%s tokens · %d%%", humanTokens(g.Tokens), (g.Tokens*200+r.Total.Tokens)/(2*r.Total.Tokens))})
	}
	out = append(out, m.kvRows(rows)...)
	if more := len(models) - modelsMost; more > 0 {
		out = append(out, st.dim.Render(i18n.F("and %d more: /usage has all", more)))
	}
	return append(out, "")
}
