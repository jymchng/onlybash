package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/termtext"
)

const maxSpendingDays = 3660

func (s *Server) mountSpendingRoutes(r chi.Router) {
	r.Get("/spending", func(w http.ResponseWriter, r *http.Request) {
		if id := r.URL.Query().Get("conversation"); id != "" {
			if s.FlushSpending != nil {
				s.FlushSpending()
			}
			sum, err := s.deps.Store.ConversationSpending(r.Context(), id)
			if err != nil {
				respondError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, core.SpendingReport{Conversation: id, To: time.Now().Format(time.DateOnly), Total: sum.Group("")})
			return
		}
		all := r.URL.Query().Get("days") == "all"
		days, err := 0, error(nil)
		if !all {
			days, err = queryInt(r, "days", 7, maxSpendingDays)
		}
		if err == nil && days == 0 && !all {
			err = errBadRequest(`parameter "days": must be at least 1, or "all"`)
		}
		if err != nil {
			respondError(w, r, err)
			return
		}
		now := time.Now()
		from := ""
		if !all {
			from = now.AddDate(0, 0, 1-days).Format(time.DateOnly)
		}
		if s.FlushSpending != nil {
			s.FlushSpending()
		}
		project := r.URL.Query().Get("project")
		if project != "" && s.ProjectKey != nil {
			project = s.ProjectKey(project)
		}
		activity, since := r.URL.Query().Get("activity") == "1", from
		if activity {
			since = ""
		}
		rows, err := s.deps.Store.ListSpending(r.Context(), since)
		if err != nil {
			respondError(w, r, err)
			return
		}
		if project != "" {
			rows = slices.DeleteFunc(rows, func(row core.Spending) bool { return row.Project != project })
		}
		var active []core.DayTokens
		if activity {
			active = activeDays(rows)
			rows = slices.DeleteFunc(rows, func(row core.Spending) bool { return row.Day < from })
		}
		out := reportSpending(rows, all)
		out.Activity = active
		if out.ByConversation, err = s.dearConversations(r.Context(), from, project); err != nil {
			respondError(w, r, err)
			return
		}
		out.Project = project
		out.Days, out.From, out.To = days, from, now.Format(time.DateOnly)
		writeJSON(w, http.StatusOK, out)
	})
}

// activeDays adds rows, which are in order, up by their day.
func activeDays(rows []core.Spending) []core.DayTokens {
	out := []core.DayTokens{}
	for _, row := range rows {
		switch n := len(out); {
		case row.Tokens() == 0:
		case n > 0 && out[n-1].Day == row.Day:
			out[n-1].Tokens += row.Tokens()
		default:
			out = append(out, core.DayTokens{Day: row.Day, Tokens: row.Tokens()})
		}
	}
	return out
}

// dearConversations are the most expensive conversations, with their titles, or
// else what they began with.
func (s *Server) dearConversations(ctx context.Context, from, project string) ([]core.ConversationSpending, error) {
	rows, err := s.deps.Store.ListConversationSpending(ctx, from, project, core.MaxConversations)
	if err != nil {
		return nil, err
	}
	out := make([]core.ConversationSpending, len(rows))
	for i, row := range rows {
		c := &out[i]
		c.SessionID, c.Project = row.Session, row.Project
		title := ""
		switch ses, err := s.deps.Store.GetSession(ctx, row.Session); {
		case err == nil:
			if title = ses.Title; title == "" {
				first, err := s.deps.Store.ListTasks(ctx, store.TaskFilter{SessionID: row.Session, Roots: true, Limit: 1})
				if err != nil {
					return nil, err
				}
				if len(first) > 0 {
					title = termtext.FirstWords(first[0].Input)
				}
			}
		case errors.Is(err, store.ErrNotFound):
			c.Deleted = true
		default:
			return nil, err
		}
		c.SpendingGroup = row.Group(title)
	}
	return out, nil
}

// reportSpending adds rows up per day (or month), project, and model of a
// provider.
func reportSpending(rows []core.Spending, months bool) *core.SpendingReport {
	var total core.Spending
	days, projects, models := map[string]*core.Spending{}, map[string]*core.Spending{}, map[string]*core.Spending{}
	for _, row := range rows {
		total.Add(row)
		day := row.Day
		if months && len(day) > 7 {
			day = day[:7]
		}
		add(days, day, row)
		add(projects, row.Project, row)
		add(models, row.Model+"\x00"+row.Provider, row)
	}
	out := &core.SpendingReport{Total: total.Group(""), ByDay: spendingGroups(days), ByProject: spendingGroups(projects), ByModel: spendingGroups(models)}
	for i := range out.ByModel {
		g := &out.ByModel[i]
		g.Name, g.Provider, _ = strings.Cut(g.Name, "\x00")
	}
	sort.Slice(out.ByDay, func(i, j int) bool { return out.ByDay[i].Name > out.ByDay[j].Name })
	return out
}

func add(sums map[string]*core.Spending, name string, row core.Spending) {
	sum := sums[name]
	if sum == nil {
		sum = &core.Spending{}
		sums[name] = sum
	}
	sum.Add(row)
}

// spendingGroups lists the sums, the most expensive first.
func spendingGroups(sums map[string]*core.Spending) []core.SpendingGroup {
	out := make([]core.SpendingGroup, 0, len(sums))
	for name, s := range sums {
		out = append(out, s.Group(name))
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
