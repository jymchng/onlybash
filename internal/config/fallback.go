package config

import (
	"slices"
	"strings"
)

// FallbackChain are the models a turn may go on with when its own is not
// available: at most three, as in Claude Code, and only allowed ones. flag is
// --fallback-model, comma separated, which goes before the setting
// fallbackModel. "default" is the default model.
func (s *Settings) FallbackChain(flag string) []string {
	chain := s.FallbackModel
	if flag != "" {
		chain = strings.Split(flag, ",")
	}
	var out []string
	for _, m := range chain {
		if m = strings.TrimSpace(m); m == "default" {
			m = s.Model
		}
		if m != "" && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	out = s.AllowedModels(out)
	return out[:min(3, len(out))]
}
