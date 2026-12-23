package api

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/core"
)

const maxSpendingDays = 3660

func (s *Server) mountSpendingRoutes(r chi.Router) {
	r.Get("/spending", func(w http.ResponseWriter, r *http.Request) {
		days, err := queryInt(r, "days", 7, maxSpendingDays)
		if err == nil && days == 0 {
			err = errBadRequest(`parameter "days": must be at least 1`)
		}
		if err != nil {
			respondError(w, r, err)
			return
		}
		now := time.Now()
		from := now.AddDate(0, 0, 1-days).Format(time.DateOnly)
		rows, err := s.deps.Store.ListSpending(r.Context(), from)
		if err != nil {
			respondError(w, r, err)
			return
		}
		out := reportSpending(rows)
		out.Days, out.From, out.To = days, from, now.Format(time.DateOnly)
		writeJSON(w, http.StatusOK, out)
	})
}

// reportSpending adds rows up per day, project and model.
func reportSpending(rows []core.Spending) *core.SpendingReport {
	var total core.Spending
	days, projects, models := map[string]core.Spending{}, map[string]core.Spending{}, map[string]core.Spending{}
	for _, row := range rows {
		total.Add(row)
		add(days, row.Day, row)
		add(projects, row.Project, row)
		add(models, row.Model, row)
	}
	out := &core.SpendingReport{Total: spendingGroup("", total), ByDay: spendingGroups(days), ByProject: spendingGroups(projects), ByModel: spendingGroups(models)}
	slices.SortFunc(out.ByDay, func(a, b core.SpendingGroup) int { return strings.Compare(b.Name, a.Name) })
	return out
}

func add(sums map[string]core.Spending, name string, row core.Spending) {
	sum := sums[name]
	sum.Add(row)
	sums[name] = sum
}

// spendingGroups lists the sums, the most expensive first.
func spendingGroups(sums map[string]core.Spending) []core.SpendingGroup {
	out := make([]core.SpendingGroup, 0, len(sums))
	for name, s := range sums {
		out = append(out, spendingGroup(name, s))
	}
	usd := func(g core.SpendingGroup) float64 {
		if g.CostUSD == nil {
			return 0
		}
		return *g.CostUSD
	}
	slices.SortFunc(out, func(a, b core.SpendingGroup) int {
		switch x, y := usd(a), usd(b); {
		case x != y && x > y, x == y && a.Tokens > b.Tokens:
			return -1
		case x != y, a.Tokens != b.Tokens:
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

func spendingGroup(name string, s core.Spending) core.SpendingGroup {
	g := core.SpendingGroup{Name: name, Tokens: s.Tokens(), InputTokens: s.InputTokens, OutputTokens: s.OutputTokens,
		CacheReadTokens: s.CacheReadTokens, CacheWriteTokens: s.CacheWriteTokens, UnpricedTokens: s.UnpricedTokens}
	if g.UnpricedTokens < g.Tokens || g.Tokens == 0 {
		g.CostUSD = &s.CostUSD
	}
	return g
}
