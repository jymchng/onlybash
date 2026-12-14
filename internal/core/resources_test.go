package core

import (
	"testing"
	"time"
)

func TestResourcesRemaining(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	r := Resources{
		MaxTokens:  1000,
		UsedTokens: 250,
		MaxCost:    5.0,
		UsedCost:   1.25,
		MaxRuntime: 600,
		StartedAt:  now.Add(-100 * time.Second),
	}
	tokens, cost, rt := r.Remaining(now)
	if tokens != 750 {
		t.Fatalf("tokens: got %d", tokens)
	}
	if cost != 3.75 {
		t.Fatalf("cost: got %v", cost)
	}
	if rt != 500*time.Second {
		t.Fatalf("runtime: got %v", rt)
	}
}

func TestResourcesRemainingZeroStart(t *testing.T) {
	t.Parallel()
	r := Resources{MaxRuntime: 60}
	_, _, rt := r.Remaining(time.Now())
	if rt != 60*time.Second {
		t.Fatalf("got %v", rt)
	}
}

func TestSessionIsAlive(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	live := &Session{LeaseExpiry: now.Add(10 * time.Second)}
	if !live.IsAlive(now) {
		t.Fatal("live session reported dead")
	}
	dead := &Session{LeaseExpiry: now.Add(-time.Second)}
	if dead.IsAlive(now) {
		t.Fatal("expired session reported alive")
	}
	noLease := &Session{}
	if !noLease.IsAlive(now) {
		t.Fatal("session without lease should be alive")
	}
}

func TestDefaultExecutionConfig(t *testing.T) {
	t.Parallel()
	c := DefaultExecutionConfig()
	if !c.Mode.Valid() {
		t.Fatalf("default mode invalid: %s", c.Mode)
	}
	// No limit by default (owner's rule): 0 means unlimited.
	if c.MaxRuntimeSec != 0 || c.MaxBudgetUSD != 0 || c.MaxTokens != 0 || c.MaxTurns != 0 {
		t.Fatalf("defaults should be unlimited: %+v", c)
	}
	if c.MaxToolOutput <= 0 {
		t.Fatalf("per-tool output cap should stay set: %+v", c)
	}
	if c.ApprovalPolicy != ApprovalSensitive {
		t.Fatalf("default approval policy: %s", c.ApprovalPolicy)
	}
}
