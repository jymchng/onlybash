package model

import (
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// EffortLevels are the reasoning effort levels, lowest first.
var EffortLevels = []string{"low", "medium", "high", "xhigh", "max"}

// TakenEffort is the level sent when want is asked of a model: want, or the
// nearest level below it that the model takes ("" for none). efforts are the
// levels the provider's reasoning.efforts lists besides low, medium and high.
func TakenEffort(wire Wire, efforts []string, id, want string) string {
	taken := EffortLevels
	switch wire {
	case WireAnthropic:
		taken = claudeEfforts(id)
	case WireOpenAI:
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

var (
	claudeName = lazyregexp.New(`(?i)claude-(opus|sonnet|haiku|fable)-(\d{1,2})(?:[-.](\d{1,2}))?(?:\D|$)`)
	oldClaude  = lazyregexp.New(`(?i)claude-(\d|instant|v\d)`)
	nameSuffix = lazyregexp.New(`(?i)(-\d{8})?(\[1m\])?$`)
)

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
