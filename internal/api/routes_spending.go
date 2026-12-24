package api

import (
	"net/http"
	"sort"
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
	sort.Slice(out.ByDay, func(i, j int) bool { return out.ByDay[i].Name > out.ByDay[j].Name })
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
	// sort.Slice, not slices.SortFunc: that makes 11 KB of code for each type.
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if x, y := usd(a), usd(b); x != y {
			return x > y
		}
		if a.Tokens != b.Tokens {
			return a.Tokens > b.Tokens
		}
		return a.Name < b.Name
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
