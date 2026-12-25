package config

import "github.com/jymchng/onlybash/internal/envvar"

// PromptSuggestions reports whether a next prompt is suggested after an
// answer. Off unless chosen: each is one more request to the model.
func PromptSuggestions(s *Settings) bool {
	return switched(envvar.PromptSuggestion, s.PromptSuggestionEnabled, false)
}

// SessionRecap reports whether a person who was away is given a recap.
func SessionRecap(s *Settings) bool { return switched(envvar.AwaySummary, s.AwaySummaryEnabled, true) }

// switched is a setting that an environment variable overrides both ways.
func switched(env string, set *bool, def bool) bool {
	switch {
	case envvar.Falsy(env):
		return false
	case envvar.Truthy(env):
		return true
	case set != nil:
		return *set
	}
	return def
}
