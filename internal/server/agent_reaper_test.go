package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

func seedAutoAgent(t *testing.T, mem *store.Memory, created time.Time) {
	t.Helper()
	if err := mem.CreateAgent(context.Background(), &core.Agent{
		ID: "agt_auto", Labels: map[string]string{"auto": "true", "auto_kind": "cli"}, CreatedAt: created,
	}); err != nil {
		t.Fatal(err)
	}
}

// TestReapAgentsHonoursAgentRetentionDays checks the mapping from the setting
// to the store sweep: default 7 days, 0 immediate, -1 disabled.
func TestReapAgentsHonoursAgentRetentionDays(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	tests := []struct {
		name    string
		days    int
		created time.Time
		want    int
	}{
		{"window keeps a fresh agent", 7, now.Add(-time.Hour), 0},
		{"window deletes an old agent", 7, now.Add(-8 * 24 * time.Hour), 1},
		{"zero deletes as soon as unreferenced", 0, now.Add(-time.Second), 1},
		{"minus one keeps everything", -1, now.Add(-365 * 24 * time.Hour), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mem := store.NewMemory()
			seedAutoAgent(t, mem, tc.created)
			srv := &Server{Config: &config.Config{AgentRetentionDays: tc.days}, Store: mem, Logger: discardLogger()}
			if got := srv.ReapAgents(context.Background(), now); got != tc.want {
				t.Fatalf("reaped %d agents, want %d", got, tc.want)
			}
		})
	}
}

// TestStartAgentReaperSweepsOnStart: the loop sweeps immediately, then waits
// for its interval, so an old agent is gone without waiting 24 h.
func TestStartAgentReaperSweepsOnStart(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mem := store.NewMemory()
	seedAutoAgent(t, mem, time.Now().Add(-30*24*time.Hour))
	srv := &Server{Config: &config.Config{AgentRetentionDays: 7}, Store: mem, Logger: discardLogger()}
	srv.StartAgentReaper(ctx, time.Hour)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := mem.GetAgent(context.Background(), "agt_auto"); errors.Is(err, store.ErrNotFound) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the reaper did not sweep on start")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
