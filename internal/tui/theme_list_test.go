package tui

import (
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// onlybash config check knows the same themes as /theme.
func TestConfigKnowsTheThemes(t *testing.T) {
	want := []string{"auto"}
	for _, e := range themes {
		want = append(want, e.name)
	}
	if got := slices.Clone(config.Themes); !slices.Equal(got, want) {
		t.Errorf("config.Themes is %q, /theme has %q", got, want)
	}
}
