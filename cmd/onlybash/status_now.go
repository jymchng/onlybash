package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/schedule"
)

// nowRow is one thing that OnlyBash does or waits for.
type nowRow struct{ what, name, about string }

// nowSessions is how many conversations are asked for their commands.
const nowSessions = 200

// printNow answers what OnlyBash does right now and what it waits for: the part
// of `onlybash status` for work that goes on while nobody looks (card #505).
func printNow(ctx context.Context, c *client.Client, shells int, now time.Time, stdout io.Writer) {
	rows, missing := nowRows(ctx, c, shells, now)
	fmt.Fprintln(stdout, "\nnow:")
	if len(rows) == 0 && len(missing) == 0 {
		fmt.Fprintln(stdout, "  nothing runs, and nothing waits")
	}
	for _, r := range rows {
		fmt.Fprintf(stdout, "  %-13s %s · %s\n", r.what, clip(r.name, 40), clip(r.about, 160))
	}
	if len(missing) > 0 {
		fmt.Fprintf(stdout, "  not read: %s\n", strings.Join(missing, ", "))
	}
}

func nowRows(ctx context.Context, c *client.Client, shells int, now time.Time) (rows []nowRow, missing []string) {
	failed := func(what string, err error) bool {
		if err != nil {
			missing = append(missing, what+" ("+clip(err.Error(), 100)+")")
		}
		return err != nil
	}
	sessions, err := c.ListSessions(ctx, nil)
	failed("conversations", err)
	names, titles := map[string]string{}, map[string]string{}
	for _, s := range sessions {
		names[s.ID], titles[s.ID] = cmp.Or(s.Title, s.ID), s.Title
	}
	name := func(id string) string { return cmp.Or(names[id], id) }

	// Questions first: these wait for the person.
	asks, err := c.ListApprovals(ctx, "", core.ApprovalPending)
	failed("questions", err)
	asked := map[string]bool{}
	for _, a := range asks {
		what := "allow " + a.Action + "? " + a.Detail
		if a.Kind == core.ApprovalKindQuestion {
			what = cmp.Or(a.Detail, "a question")
		}
		asked[a.TaskID] = true
		rows = append(rows, nowRow{"waits for you", name(a.SessionID), "since " + forTime(now, a.RequestedAt) + " · onlybash attach " + a.SessionID + " · " + what})
	}

	tasks, err := c.ListTasks(ctx, nil)
	failed("turns", err)
	byID, agents := map[string]*core.Task{}, map[string]int{}
	for _, t := range tasks {
		byID[t.ID] = t
	}
	var tops []*core.Task
	for _, t := range tasks {
		switch {
		case t.State.Terminal():
		case t.ParentTaskID == "":
			tops = append(tops, t)
		default:
			top := t
			for i := 0; i < 20 && byID[top.ParentTaskID] != nil; i++ {
				top = byID[top.ParentTaskID]
			}
			agents[top.SessionID]++
			names[t.SessionID] = cmp.Or(names[t.SessionID], name(top.SessionID))
		}
	}
	turn := map[string]bool{} // the conversations with a turn at work
	for _, t := range tops {
		turn[t.SessionID] = true
		about := "for " + forTime(now, cmp.Or(t.StartedAt, &t.CreatedAt).UTC())
		if n := agents[t.SessionID]; n > 0 {
			about += " · " + count(n, "agent", "agents")
		}
		if asked[t.ID] {
			continue // it stands above
		}
		rows = append(rows, nowRow{"works", name(t.SessionID), about + " · " + clip(t.Input, 80)})
	}
	for id, n := range agents {
		if !turn[id] {
			rows = append(rows, nowRow{"works", name(id), count(n, "agent", "agents") + " in the background"})
		}
	}

	runs, err := c.ListWorkflowRuns(ctx, "", "")
	failed("goal-max runs", err)
	for _, r := range runs {
		about := r.Intent
		switch {
		case r.State.Terminal():
			continue
		case r.ResumeAt != nil:
			about = "goes on by itself at " + core.ClockTime(*r.ResumeAt, now) + " · " + strings.ReplaceAll(r.PauseReason, "_", " ") + " · " + r.PauseDetail
		case r.State != core.WorkflowRunning:
			about = string(r.State) + ", goes on with: onlybash goal-max resume " + r.ID + " · " + strings.ReplaceAll(cmp.Or(r.PauseReason, "by you"), "_", " ") + " " + r.PauseDetail
		default:
			about = goalFlowCell(r) + " · " + about
		}
		rows = append(rows, nowRow{"goal-max", cmp.Or(titles[r.SessionID], r.Intent), about})
	}
	for _, s := range sessions {
		if s.Goal != nil {
			about := s.Goal.Status
			checked := about == core.GoalChecking && now.Sub(s.Goal.UpdatedAt) < 3*time.Minute
			if !turn[s.ID] && !checked { // only its terminal drives it, and that may be gone
				about = "goes on in its terminal, or with a message after: onlybash --resume " + s.ID
			}
			rows = append(rows, nowRow{"goal", name(s.ID), about + " · " + s.Goal.Condition})
		}
	}

	if shells > 0 {
		recent := slices.Clone(sessions)
		sort.Slice(recent, func(i, j int) bool { return recent[i].UpdatedAt.After(recent[j].UpdatedAt) })
		for i, s := range recent {
			if shells <= 0 || i >= nowSessions {
				break
			}
			list, err := c.ListShells(ctx, s.ID)
			if err != nil {
				continue
			}
			for _, sh := range list {
				if sh.State != "running" || !sh.Background {
					continue
				}
				shells--
				what, about := "command", sh.Command
				if sh.Workflow != nil {
					what, about = "workflow", sh.Workflow.Name
					if sh.Workflow.Paused {
						about += " · paused, goes on from /workflows"
					}
				}
				rows = append(rows, nowRow{what, name(s.ID), "for " + forTime(now, sh.StartedAt) + " · " + about})
			}
		}
		if shells > 0 {
			missing = append(missing, count(shells, "background command", "background commands"))
		}
	}

	list, err := c.ListSchedules(ctx)
	failed("schedules", err)
	sort.SliceStable(list, func(i, j int) bool {
		at := func(s *core.ScheduleView) time.Time {
			if s.NextAt == nil {
				return now.AddDate(100, 0, 0)
			}
			return *s.NextAt
		}
		return at(list[i]).Before(at(list[j]))
	})
	for _, s := range list {
		about := "next " + schedule.Next(s.Schedule)
		switch s.Status {
		case core.ScheduleActive:
		case core.SchedulePaused:
			about = "paused, goes on with: onlybash schedule resume " + s.ID
			if s.StatusReason != "" {
				about += " · " + s.StatusReason
			}
		default:
			continue
		}
		rows = append(rows, nowRow{"schedule", cmp.Or(s.Name, s.Prompt), about})
	}
	return rows, missing
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// forTime is how long ago t was: "5m", "3h12m", "2d4h".
func forTime(now, t time.Time) string {
	d := max(0, now.Sub(t))
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd%dh", int(d.Hours())/24, int(d.Hours())%24)
}
