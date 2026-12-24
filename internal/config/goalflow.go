package config

// goal-max settings (PRD-026): settings key goalFlow, in the user, project
// and local files with the usual precedence, and three environment
// variables. Values that cannot work fall back to the default and are
// reported by `onlybash config check`; values over a ceiling are clamped
// and reported. Never a start-up error.

import (
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// GoalFlowPhases are goal-max's phases, the keys of goalFlow.models.
var GoalFlowPhases = []string{"clarify", "decide_goals", "implement_goal", "verify_goal", "summarize"}

// GoalFlowSettings is settings goalFlow.
type GoalFlowSettings struct {
	// Models picks a model per phase (empty: the session's model).
	Models map[string]string `json:"models,omitempty"`
	// MaxPhaseAttempts is the idle-attempt budget per phase visit.
	MaxPhaseAttempts int `json:"maxPhaseAttempts,omitempty"`
	// SkipClarify starts runs at decide_goals.
	SkipClarify *bool           `json:"skipClarify,omitempty"`
	Limits      *GoalFlowLimits `json:"limits,omitempty"`
}

// GoalFlowLimits bound a run's goal list (PRD-020 §6).
type GoalFlowLimits struct {
	MaxGoals         int `json:"maxGoals,omitempty"`
	MaxGoalTextChars int `json:"maxGoalTextChars,omitempty"`
	MaxReasonChars   int `json:"maxReasonChars,omitempty"`
	MaxReceipts      int `json:"maxReceipts,omitempty"`
}

// merged overlays o (a later file) on g.
func (g *GoalFlowSettings) merged(o *GoalFlowSettings) *GoalFlowSettings {
	out := GoalFlowSettings{}
	if g != nil {
		out = *g
		out.Models = map[string]string{}
		for k, v := range g.Models {
			out.Models[k] = v
		}
		if g.Limits != nil {
			l := *g.Limits
			out.Limits = &l
		}
	}
	for k, v := range o.Models {
		if out.Models == nil {
			out.Models = map[string]string{}
		}
		out.Models[k] = v
	}
	if o.MaxPhaseAttempts != 0 {
		out.MaxPhaseAttempts = o.MaxPhaseAttempts
	}
	if o.SkipClarify != nil {
		out.SkipClarify = o.SkipClarify
	}
	if o.Limits != nil {
		if out.Limits == nil {
			out.Limits = &GoalFlowLimits{}
		}
		set := func(dst *int, v int) {
			if v != 0 {
				*dst = v
			}
		}
		set(&out.Limits.MaxGoals, o.Limits.MaxGoals)
		set(&out.Limits.MaxGoalTextChars, o.Limits.MaxGoalTextChars)
		set(&out.Limits.MaxReasonChars, o.Limits.MaxReasonChars)
		set(&out.Limits.MaxReceipts, o.Limits.MaxReceipts)
	}
	return &out
}

// GoalFlowConfig is the effective goal-max configuration.
type GoalFlowConfig struct {
	Disabled         bool              `json:"disabled"`
	Models           map[string]string `json:"models"`
	MaxPhaseAttempts int               `json:"maxPhaseAttempts"`
	SkipClarify      bool              `json:"skipClarify"`
	MaxGoals         int               `json:"maxGoals"`
	MaxGoalTextChars int               `json:"maxGoalTextChars"`
	MaxReasonChars   int               `json:"maxReasonChars"`
	MaxReceipts      int               `json:"maxReceipts"`
}

// goalFlowBound is one numeric setting's default and ceiling.
type goalFlowBound struct {
	key          string
	def, ceiling int
}

var (
	boundAttempts = goalFlowBound{"goalFlow.maxPhaseAttempts", 5, 20}
	boundGoals    = goalFlowBound{"goalFlow.limits.maxGoals", 1000, 10000}
	boundText     = goalFlowBound{"goalFlow.limits.maxGoalTextChars", 4096, 65536}
	boundReason   = goalFlowBound{"goalFlow.limits.maxReasonChars", 2048, 16384}
	boundReceipts = goalFlowBound{"goalFlow.limits.maxReceipts", 128, 1024}
)

// resolve applies a bound: 0 is the default, a negative value is reported
// and defaulted, a value over the ceiling is reported and clamped.
func (b goalFlowBound) resolve(v int, problems *[]error) int {
	switch {
	case v == 0:
		return b.def
	case v < 0:
		*problems = append(*problems, errs.Errorf("%s: %d is not valid (want a positive number); using %d", b.key, v, b.def))
		return b.def
	case v > b.ceiling:
		*problems = append(*problems, errs.Errorf("%s: %d is over the ceiling %d; using %d", b.key, v, b.ceiling, b.ceiling))
		return b.ceiling
	}
	return v
}

// ResolveGoalFlow is the effective configuration and the problems found
// in it (never fatal). Environment variables win over the files.
func (s *Settings) ResolveGoalFlow() (GoalFlowConfig, []error) {
	var problems []error
	g := s.GoalFlow
	if g == nil {
		g = &GoalFlowSettings{}
	}
	lim := GoalFlowLimits{}
	if g.Limits != nil {
		lim = *g.Limits
	}
	attempts, maxGoals := g.MaxPhaseAttempts, lim.MaxGoals
	envInt := func(name string, dst *int) {
		v := strings.TrimSpace(os.Getenv(name))
		if v == "" {
			return
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			problems = append(problems, errs.Errorf("%s: %q is not a number; ignored", name, v))
			return
		}
		*dst = n
	}
	envInt("ONLYBASH_GOAL_FLOW_MAX_PHASE_ATTEMPTS", &attempts)
	envInt("ONLYBASH_GOAL_FLOW_MAX_GOALS", &maxGoals)
	c := GoalFlowConfig{
		Models:           map[string]string{},
		MaxPhaseAttempts: boundAttempts.resolve(attempts, &problems),
		MaxGoals:         boundGoals.resolve(maxGoals, &problems),
		MaxGoalTextChars: boundText.resolve(lim.MaxGoalTextChars, &problems),
		MaxReasonChars:   boundReason.resolve(lim.MaxReasonChars, &problems),
		MaxReceipts:      boundReceipts.resolve(lim.MaxReceipts, &problems),
		SkipClarify:      g.SkipClarify != nil && *g.SkipClarify,
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ONLYBASH_DISABLE_GOAL_FLOW"))) {
	case "", "0", "false", "no":
	default:
		c.Disabled = true
	}
	known := map[string]bool{}
	for _, p := range GoalFlowPhases {
		known[p] = true
	}
	keys := make([]string, 0, len(g.Models))
	for k := range g.Models {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := strings.TrimSpace(g.Models[k])
		switch {
		case !known[k]:
			problems = append(problems, errs.Errorf("goalFlow.models.%s: not a phase (want %s); ignored", k, strings.Join(GoalFlowPhases, ", ")))
		case v != "" && len(s.AvailableModels) > 0 && !containsFold(s.AvailableModels, v):
			problems = append(problems, errs.Errorf("goalFlow.models.%s: %q is not in availableModels; using the session's model", k, v))
		case v != "":
			c.Models[k] = v
		}
	}
	return c, problems
}

func containsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}
