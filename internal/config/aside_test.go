package config

import (
	"testing"

	"github.com/jymchng/onlybash/internal/envvar"
)

// Card #P35: a suggestion costs money, so it is off until it is chosen; the
// environment wins over the setting both ways.
func TestAsideSwitches(t *testing.T) {
	on, off := true, false
	for _, c := range []struct {
		env            string
		set            *bool
		suggest, recap bool
	}{
		{"", nil, false, true}, {"", &on, true, true}, {"", &off, false, false},
		{"1", &off, true, true}, {"false", &on, false, false},
	} {
		t.Setenv(envvar.PromptSuggestion, c.env)
		t.Setenv(envvar.AwaySummary, c.env)
		s := &Settings{PromptSuggestionEnabled: c.set, AwaySummaryEnabled: c.set}
		if a, b := PromptSuggestions(s), SessionRecap(s); a != c.suggest || b != c.recap {
			t.Errorf("%q, %v: suggestions %v, recap %v", c.env, c.set, a, b)
		}
	}
	committed := (&Settings{PromptSuggestionEnabled: &on, AwaySummaryEnabled: &on}).narrowed()
	if committed.PromptSuggestionEnabled != nil || committed.AwaySummaryEnabled != nil {
		t.Error("a repository turned one on")
	}
	committed = (&Settings{PromptSuggestionEnabled: &off, AwaySummaryEnabled: &off}).narrowed()
	if committed.PromptSuggestionEnabled == nil || committed.AwaySummaryEnabled == nil {
		t.Error("a repository could not turn them off")
	}
}
