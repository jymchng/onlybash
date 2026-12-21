package server

// Agent record lifecycle (PRD-035): the periodic reaper deletes auto-created
// agents that nothing references any more. Hand-made agents are never
// candidates, and agentRetentionDays bounds how long an unreferenced one is
// kept.

import (
	"context"
	"log/slog"
	"time"

	"github.com/jymchng/onlybash/internal/store"
)

// AgentReaperInterval is how often a long-lived server sweeps agent records.
const AgentReaperInterval = 24 * time.Hour

// StartAgentReaper runs one sweep now and then every interval until ctx ends.
// It does nothing when agentRetentionDays is -1 (keep everything). The sweep
// is logged with the number of agents it deleted.
func (s *Server) StartAgentReaper(ctx context.Context, interval time.Duration) {
	if s.Config == nil || s.Config.AgentRetentionDays < 0 {
		return
	}
	if interval <= 0 {
		interval = AgentReaperInterval
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			s.ReapAgents(ctx, time.Now())
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// ReapAgents runs one reaper sweep, returning how many agents it deleted.
// AgentRetentionCutoff turns agentRetentionDays into the age bound: -1
// disables it, 0 reaps anything unreferenced, n keeps agents younger than n
// days.
func (s *Server) ReapAgents(ctx context.Context, now time.Time) int {
	if s.Config == nil {
		return 0
	}
	before, ok := store.AgentRetentionCutoff(s.Config.AgentRetentionDays, now)
	if !ok {
		return 0
	}
	logger := s.Logger
	if logger == nil {
		logger = slog.Default()
	}
	ids, err := s.Store.ReapAgents(ctx, store.AgentReapOptions{Before: before})
	if err != nil {
		if ctx.Err() == nil {
			logger.Warn("agent reaper", "err", err)
		}
		return 0
	}
	logger.Info("agent reaper", "deleted", len(ids))
	return len(ids)
}
