package config

import (
	"strings"
	"testing"
)

// PRD-026: goalFlow defaults, clamping, invalid values reported, per-phase
// models checked against availableModels, environment precedence.
func TestResolveGoalFlow(t *testing.T) {
	t.Setenv("ONLYBASH_GOAL_FLOW_MAX_PHASE_ATTEMPTS", "")
	t.Setenv("ONLYBASH_GOAL_FLOW_MAX_GOALS", "")
	t.Setenv("ONLYBASH_DISABLE_GOAL_FLOW", "")
	c, problems := (&Settings{}).ResolveGoalFlow()
	if len(problems) != 0 || c.MaxPhaseAttempts != 5 || c.MaxGoals != 1000 || c.MaxGoalTextChars != 4096 || c.MaxReasonChars != 2048 || c.MaxReceipts != 128 || c.Disabled || c.SkipClarify {
		t.Fatalf("defaults %+v %v", c, problems)
	}
	yes := true
	s := &Settings{AvailableModels: []string{"big", "small"}, GoalFlow: &GoalFlowSettings{
		MaxPhaseAttempts: 50, SkipClarify: &yes,
		Models: map[string]string{"implement_goal": "big", "verify_goal": "nope", "dance": "small"},
		Limits: &GoalFlowLimits{MaxGoals: -3, MaxGoalTextChars: 100000, MaxReceipts: 64},
	}}
	c, problems = s.ResolveGoalFlow()
	if c.MaxPhaseAttempts != 20 || c.MaxGoals != 1000 || c.MaxGoalTextChars != 65536 || c.MaxReceipts != 64 || !c.SkipClarify {
		t.Fatalf("clamped %+v", c)
	}
	if len(c.Models) != 1 || c.Models["implement_goal"] != "big" {
		t.Fatalf("models %v", c.Models)
	}
	joined := ""
	for _, p := range problems {
		joined += p.Error() + "\n"
	}
	for _, want := range []string{"maxPhaseAttempts: 50 is over the ceiling 20", "maxGoals: -3 is not valid", "maxGoalTextChars: 100000 is over", "verify_goal: \"nope\" is not in availableModels", "models.dance: not a phase"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing problem %q in\n%s", want, joined)
		}
	}
	if errs := s.Check(); len(errs) != len(problems) {
		t.Fatalf("config check reports %d of %d problems", len(errs), len(problems))
	}
	t.Setenv("ONLYBASH_GOAL_FLOW_MAX_PHASE_ATTEMPTS", "3")
	t.Setenv("ONLYBASH_GOAL_FLOW_MAX_GOALS", "abc")
	t.Setenv("ONLYBASH_DISABLE_GOAL_FLOW", "1")
	c, problems = s.ResolveGoalFlow()
	if c.MaxPhaseAttempts != 3 || !c.Disabled {
		t.Fatalf("env %+v", c)
	}
	found := false
	for _, p := range problems {
		found = found || strings.Contains(p.Error(), "ONLYBASH_GOAL_FLOW_MAX_GOALS")
	}
	if !found {
		t.Fatal("a bad env value was not reported")
	}
}

// Later files override earlier ones key by key; daemonAutoUpgrade merges
// too (it was dropped before).
func TestGoalFlowAndAutoUpgradeMerge(t *testing.T) {
	no := false
	base := &Settings{GoalFlow: &GoalFlowSettings{MaxPhaseAttempts: 7, Models: map[string]string{"clarify": "a"}, Limits: &GoalFlowLimits{MaxGoals: 50}}}
	base.merge(&Settings{DaemonAutoUpgrade: "off", GoalFlow: &GoalFlowSettings{SkipClarify: &no, Models: map[string]string{"summarize": "b"}, Limits: &GoalFlowLimits{MaxReceipts: 9}}})
	g := base.GoalFlow
	if base.DaemonAutoUpgrade != "off" || g.MaxPhaseAttempts != 7 || g.Models["clarify"] != "a" || g.Models["summarize"] != "b" || g.Limits.MaxGoals != 50 || g.Limits.MaxReceipts != 9 || g.SkipClarify == nil {
		t.Fatalf("merged %+v %+v %s", g, g.Limits, base.DaemonAutoUpgrade)
	}
}
