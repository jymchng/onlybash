package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A hook's rule goes to the person's own files, and to no other.
func TestHookEditsOwnSettings(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	dir := gitRepo(t)
	var store runtime.RuleStore = projectRules(dir)
	edit := store.(runtime.RuleEditor).Edit
	for where, path := range map[string]string{"localSettings": config.LocalProjectSettingsPath(dir), "userSettings": config.SettingsPath()} {
		file, err := edit(where, "deny", "Bash(touch *)", true)
		data, _ := os.ReadFile(path)
		if err != nil || file != path || !strings.Contains(string(data), "Bash(touch *)") {
			t.Errorf("%s: %s %v %s", where, file, err, data)
		}
		if _, err := edit(where, "deny", "Bash(touch *)", false); err != nil {
			t.Error(err)
		}
		if data, _ = os.ReadFile(path); strings.Contains(string(data), "touch") {
			t.Errorf("%s: still there: %s", where, data)
		}
	}
	if _, err := edit("projectSettings", "allow", "Bash", true); err == nil {
		t.Error("the shared file was taken")
	}
	if _, err := os.Stat(filepath.Join(dir, ".onlybash", "settings.json")); err == nil {
		t.Error("the shared file was written")
	}
}
