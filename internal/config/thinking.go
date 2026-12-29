package config

import (
	"slices"

	"github.com/jymchng/onlybash/internal/envvar"
)

// ThinkingOff is alwaysThinkingEnabled for a run in projectDir. sources are as
// for PermissionRules. A repository can only turn thinking off.
func ThinkingOff(projectDir string, sources []string, flag ...*Settings) bool {
	off := false
	add := func(source, path string) {
		if source != "" && len(sources) > 0 && !slices.Contains(sources, source) {
			return
		}
		if s, err := readLayerOr(path, flag, readKnownLayer); err == nil && s != nil && s.AlwaysThinkingEnabled != nil {
			off = !*s.AlwaysThinkingEnabled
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
	return off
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
