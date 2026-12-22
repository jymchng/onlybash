package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBackgroundWakeProjectOnlyLowers(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	write := func(dir, body string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, SettingsFile), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		user, project string
		on            bool
		limit         int
	}{
		{`{}`, `{}`, true, 10},
		{`{}`, `{"backgroundWakeLimit": 3}`, true, 3},
		{`{}`, `{"backgroundWakeLimit": 50}`, true, 10},
		{`{"backgroundWakeLimit": 20}`, `{"backgroundWakeLimit": 15}`, true, 15},
		{`{"backgroundWake": false}`, `{"backgroundWake": true}`, false, 10},
		{`{}`, `{"backgroundWake": false}`, false, 10},
		{`{"backgroundWakeLimit": -1}`, `{}`, false, 0},
		{`{}`, `{broken`, false, 0},
	} {
		write(home, c.user)
		write(filepath.Join(project, ProjectDir), c.project)
		if on, limit := BackgroundWake(project); on != c.on || limit != c.limit {
			t.Errorf("user %s project %s: %v %d", c.user, c.project, on, limit)
		}
	}
}
