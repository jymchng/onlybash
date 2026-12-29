package config

import (
	"slices"

	"github.com/jymchng/onlybash/internal/envvar"
)

// ThinkingOff is alwaysThinkingEnabled for a run in projectDir. sources are as
// for PermissionRules. A repository can only turn thinking off.
func ThinkingOff(projectDir string, sources []string, flag ...*Settings) bool {
	on := lastSwitch(projectDir, sources, flag, func(s *Settings) *bool { return s.AlwaysThinkingEnabled })
	return on != nil && !*on
}

// ThinkingSummaries is showThinkingSummaries for a run, read in the same way.
func ThinkingSummaries(projectDir string, sources []string, flag ...*Settings) bool {
	on := lastSwitch(projectDir, sources, flag, func(s *Settings) *bool { return s.ShowThinkingSummaries })
	return on != nil && *on
}

// lastSwitch is what the last of the settings files that say something about a
// switch says; nil when none does.
func lastSwitch(projectDir string, sources []string, flag []*Settings, of func(*Settings) *bool) (last *bool) {
	add := func(source, path string) {
		if source != "" && len(sources) > 0 && !slices.Contains(sources, source) {
			return
		}
		if s, err := readLayerOr(path, flag, readKnownLayer); err == nil && s != nil && of(s) != nil {
			last = of(s)
		}
	}
	add(SourceUser, SettingsPath())
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		add(SourceProject, shared)
		add(SourceLocal, local)
	}
	if flagLayer(flag) != nil {
		add("", FlagPath)
	}
	add("", ManagedSettingsPath())
	return last
}

// ThinkingNow is whether a conversation that starts here has the model's
// thinking off, and whether something was said about it. MAX_THINKING_TOKENS
// goes before the setting: 0 is off, any other number on. The number itself is
// for models with a fixed budget; here the effort level does that.
func (s *Settings) ThinkingNow() (off, said bool) {
	if n, ok := envvar.Digits(envvar.MaxThinkingTokens); ok {
		return n == 0, true
	}
	if s == nil || s.AlwaysThinkingEnabled == nil {
		return false, false
	}
	return !*s.AlwaysThinkingEnabled, !*s.AlwaysThinkingEnabled
}
