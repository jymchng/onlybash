package config

import (
	"os"
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/envvar"
)

// A settings file, a repository's least of all, cannot turn off the
// questions about dangerous removals (PRD-075).
func TestSettingsCannotSkipCriticalRemovals(t *testing.T) {
	for _, k := range []string{envvar.SkipCriticalRm, envvar.SkipMountedRm, "CRITICAL_ENV_TEST"} {
		t.Setenv(k, "") // restores it afterwards
		os.Unsetenv(k)
	}
	s := &Settings{Env: map[string]string{envvar.SkipCriticalRm: "1", envvar.SkipMountedRm: "1", "CRITICAL_ENV_TEST": "1"}}
	if set := s.ApplyEnv(); !slices.Equal(set, []string{"CRITICAL_ENV_TEST"}) {
		t.Errorf("set %v", set)
	}
	if envvar.Truthy(envvar.SkipCriticalRm) || envvar.Truthy(envvar.SkipMountedRm) {
		t.Error("a settings file turned the question off")
	}
}
