package server

import (
	"context"
	"log/slog"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// spentBy adds each reply of a run, or of a call made for its conversation,
// to what its project spent (PRD-078). Subagents are runs of their own, so
// they are counted there and nowhere else. It is nil for a run that leaves
// nothing behind.
func (s *Server) spentBy(ctx context.Context, task *core.Task) func(modelID string, sentAt time.Time, u model.Usage, usd float64, priced bool) {
	if task != nil && task.Metadata[NoSpendingKey] == "true" {
		return nil
	}
	project := settingsDir(task) // a subagent's worktree has its parent's
	if s.ext != nil && s.ext.localProjects {
		project = config.ProjectKey(project)
	}
	ctx = context.WithoutCancel(ctx) // the reply is paid for
	return func(modelID string, sentAt time.Time, u model.Usage, usd float64, priced bool) {
		sp := core.Spending{
			Day: sentAt.Local().Format(time.DateOnly), Project: project, Model: modelID, CostUSD: usd,
			InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CacheReadTokens: u.CacheRead, CacheWriteTokens: u.CacheWrite,
		}
		if !priced {
			sp.UnpricedTokens = sp.Tokens()
		}
		if sp.Tokens() == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := s.Store.AddSpending(ctx, sp); err != nil {
			slog.Warn("record spending", "err", err)
		}
	}
}

// latestTask is a session's newest task, or nil.
func (s *Server) latestTask(ctx context.Context, sessionID string) *core.Task {
	tasks, err := s.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true, Descending: true, Limit: 1})
	if err != nil || len(tasks) == 0 {
		return nil
	}
	return tasks[0]
}
