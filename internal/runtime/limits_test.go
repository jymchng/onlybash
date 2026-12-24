package runtime

import (
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/memory"
)

func TestEffectiveExecutionPreservesExplicitLimits(t *testing.T) {
	cfg := &Config{
		Agent: &core.Agent{Execution: core.ExecutionConfig{
			MaxTokens: 1000, MaxTurns: 9, MaxBudgetUSD: 1.5,
		}},
		Task: &core.Task{Execution: core.ExecutionConfig{
			MaxTurns: 4, MaxBudgetUSD: 2,
		}},
		Execution: core.ExecutionConfig{MaxRuntimeSec: 300},
	}
	got := effectiveExecution(cfg)
	if got.MaxTokens != 1000 || got.MaxTurns != 4 || got.MaxBudgetUSD != 2 || got.MaxRuntimeSec != 300 {
		t.Fatalf("merged limits = %+v", got)
	}
	if got.MaxToolOutput != 64*1024 || got.ApprovalPolicy != core.ApprovalSensitive {
		t.Fatalf("defaults lost: %+v", got)
	}
}

func TestEffectiveExecutionOnlyBashMaxTurns(t *testing.T) {
	base := &Config{}
	if got := effectiveExecution(base); got.MaxTurns != 0 {
		t.Fatalf("default MaxTurns = %d, want unlimited", got.MaxTurns)
	}

	t.Setenv("ONLYBASH_MAX_TURNS", "7")
	if got := effectiveExecution(base); got.MaxTurns != 7 {
		t.Fatalf("env MaxTurns = %d, want 7", got.MaxTurns)
	}

	higher := &Config{Task: &core.Task{Execution: core.ExecutionConfig{MaxTurns: 20}}}
	if got := effectiveExecution(higher); got.MaxTurns != 7 {
		t.Fatalf("env did not lower higher task cap: %d", got.MaxTurns)
	}

	lower := &Config{Task: &core.Task{Execution: core.ExecutionConfig{MaxTurns: 3}}}
	if got := effectiveExecution(lower); got.MaxTurns != 3 {
		t.Fatalf("env raised lower task cap: %d", got.MaxTurns)
	}

	unlimited := &Config{Task: &core.Task{Execution: core.ExecutionConfig{Unlimited: true, MaxTurns: 20}}}
	if got := effectiveExecution(unlimited); got.MaxTurns != 0 || !got.Unlimited {
		t.Fatalf("env capped an unlimited task: %+v", got)
	}
}

func TestSafetyBoundsRemain(t *testing.T) {
	if got := core.DefaultExecutionConfig().MaxToolOutput; got != 64*1024 {
		t.Fatalf("default per-tool output cap = %d", got)
	}
	if got := memoryPromptLimit(&Config{}, core.DefaultExecutionConfig(), ""); got != memory.MaxPromptBytes {
		t.Fatalf("unlimited memory prompt limit = %d, want %d", got, memory.MaxPromptBytes)
	}
	if got := effectiveMaxInputBytes(core.DefaultExecutionConfig()); got != 0 {
		t.Fatalf("unlimited input guard = %d, want disabled", got)
	}
	if got := effectiveMaxInputBytes(core.ExecutionConfig{MaxTokens: 400000}); got != 100000 {
		t.Fatalf("input guard = %d, want MaxTokens/4", got)
	}
}
