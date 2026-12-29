package model

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// EffortLevels are the reasoning effort levels, lowest first.
var EffortLevels = []string{"low", "medium", "high", "xhigh", "max"}

// TakenEffort is the level sent when want is asked of a model: want, or the
// nearest level below it that the model takes ("" for none). efforts are the
// levels the provider's reasoning.efforts lists besides low, medium and high;
// set but empty, it takes none.
func TakenEffort(wire Wire, efforts []string, id, want string) string {
	if (ReasoningConfig{Efforts: efforts}).never() {
		return ""
	}
	taken := EffortLevels
	switch wire {
	case WireAnthropic:
		taken = claudeEfforts(id)
	case WireOpenAI, WireResponses:
		taken = append(slices.Clone(efforts), EffortLevels[:3]...)
	case WireCodex:
		taken = EffortLevels[:3]
	}
	for i := slices.Index(EffortLevels, want); i >= 0; i-- {
		if slices.Contains(taken, EffortLevels[i]) {
			return EffortLevels[i]
		}
	}
	return ""
}

// claudeEfforts are the levels a model of the Anthropic API takes. Sending
// one to a Claude that takes none is an error there; a model this does not
// know takes all.
func claudeEfforts(id string) []string {
	family, version := ClaudeVersion(id)
	switch {
	case family == "" && oldClaude.MatchString(id):
		return nil
	case family == "" || family == "fable", family == "haiku" && version >= 505,
		family == "opus" && version >= 407, family == "sonnet" && version >= 500:
		return EffortLevels
	case family != "haiku" && version == 406:
		return []string{"low", "medium", "high", "max"}
	case family == "opus" && version == 405:
		return EffortLevels[:3]
	}
	return nil
}

// ClaudeThinkingStops reports whether a Claude model takes a request with its
// thinking turned off. From 5.5 on, and in the Fable family, none does.
func ClaudeThinkingStops(id string) bool {
	family, version := ClaudeVersion(id)
	return family != "" && family != "fable" && version < 505
}

// claudeThinks reports whether a Claude model thinks when a request says
// nothing about it, and leaves the text of it out. For the others the same
// words would turn thinking on, and that costs.
func claudeThinks(id string) bool {
	family, version := ClaudeVersion(id)
	return family == "fable" || family == "haiku" && version >= 505 || (family == "opus" || family == "sonnet") && version >= 500
}

var (
	claudeName = lazyregexp.New(`(?i)claude-(opus|sonnet|haiku|fable)-(\d{1,2})(?:[-.](\d{1,2}))?(?:\D|$)`)
	oldClaude  = lazyregexp.New(`(?i)claude-(\d|instant|v\d)`)
	nameSuffix = lazyregexp.New(`(?i)(-\d{8})?(\[1m\])?$`)
)

// AliasFamily is the Claude family that a model's alias stands for, "" for a
// model's own name. plan is about opusplan, which is another model in plan mode.
func AliasFamily(name string, plan bool) string {
	switch name = strings.ToLower(name); name {
	case "opus", "sonnet", "haiku", "fable":
		return name
	case "best":
		return "opus"
	case PlanAlias:
		if plan {
			return "opus"
		}
		return "sonnet"
	}
	return ""
}

// PlanAlias is the alias for opus in plan mode and sonnet in every other.
const PlanAlias = "opusplan"

// ClaudeVersion is the family of a Claude model and its version as major*100
// + minor (opus, 406 for claude-opus-4-6), or "" for any other model.
func ClaudeVersion(id string) (family string, version int) {
	m := claudeName.FindStringSubmatch(id)
	if m == nil {
		return "", 0
	}
	major, _ := strconv.Atoi(m[2])
	minor, _ := strconv.Atoi(m[3])
	return strings.ToLower(m[1]), major*100 + minor
}

// CanonicalName is the name a model's own settings are kept under, the same
// for every spelling of one Claude model: with a date, [1m], or a provider's
// prefix.
func CanonicalName(id string) string {
	if family, v := ClaudeVersion(id); family != "" {
		name := "claude-" + family + "-" + strconv.Itoa(v/100)
		if v%100 > 0 {
			name += "-" + strconv.Itoa(v%100)
		}
		return name
	}
	return nameSuffix.ReplaceAllString(strings.TrimSpace(id), "")
}

// noEffort are the endpoints and models that refused a request for its effort
// (card #321).
var noEffort Lessons[bool]

// effortNames are the words a refusal of the effort uses. The request's own
// text may say "effort", so that word alone does not count.
var effortNames = []string{"output_config", "reasoning_effort", "reasoning.effort", "effort parameter"}

// refusesEffort reports whether a refusal is about the effort.
func refusesEffort(text string) bool {
	text = strings.ToLower(text)
	for _, n := range effortNames {
		if strings.Contains(text, n) {
			return true
		}
	}
	return false
}

// withoutRefusedEffort runs call with req, and once more without an effort
// when the server refuses the request because of it. The response says so
// (EffortRefused), also when an earlier refusal kept the effort out.
func withoutRefusedEffort(ctx context.Context, cfg ProviderConfig, req Request, call func(Request) (*Response, error)) (*Response, error) {
	if cfg.Reasoning.never() {
		req.Effort = ""
	}
	if req.Effort == "" {
		return call(req)
	}
	name := firstNonEmpty(req.Model, cfg.Model)
	key := cfg.Name + "\x00" + cfg.BaseURL + "\x00" + name
	wanted := req.Effort
	_, refused := noEffort.Of(ctx, key)
	if !refused {
		resp, err := call(req)
		if !errors.Is(err, ErrInvalidRequest) || !refusesEffort(err.Error()) {
			return resp, err
		}
	}
	req.Effort = ""
	resp, err := call(req)
	if err == nil {
		noEffort.Learn(ctx, key, true, nil) // model.effort_off tells of it
		resp.EffortRefused = &EffortRefusal{Provider: cfg.displayName(), Model: name, Effort: wanted}
	}
	return resp, err
}
