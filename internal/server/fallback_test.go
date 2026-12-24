package server

import (
	"os"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

func TestFallbackModels(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(home)
	for _, c := range []struct{ settings, flag, want string }{
		{`{}`, "", ""},
		{`{}`, "a, b,,a", "a b"},
		{`{"fallbackModel":["a","b","a","c","d"]}`, "", "a b c"},
		{`{"fallbackModel":["a"]}`, "b", "b"},
		{`{"fallbackModel":["x","default"],"model":"m"}`, "", "x m"},
		{`{"fallbackModel":["x","t-1"],"availableModels":["t-*"]}`, "", "t-1"},
		{`{broken`, "b", "b"},
	} {
		if err := os.WriteFile(config.SettingsPath(), []byte(c.settings), 0o600); err != nil {
			t.Fatal(err)
		}
		got := fallbackModels(&core.Task{Metadata: map[string]string{fallbackModelKey: c.flag}})
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s with %q: %v, want %s", c.settings, c.flag, got, c.want)
		}
	}
	if errs := (&config.Settings{FallbackModel: []string{"a", " "}}).Check(); len(errs) != 1 || !strings.Contains(errs[0].Error(), "fallbackModel") {
		t.Errorf("check: %v", errs)
	}
}
