package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebAllowed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	managed := filepath.Join(home, "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	for _, c := range []struct {
		managed, own string
		ok           bool
	}{
		{"", "", true},
		{`{"disableWebUI":false}`, `{"disableWebUI":false}`, true},
		{`{"disableWebUI":true}`, `{"disableWebUI":false}`, false},
		{`{"disableWebUI":false}`, `{"disableWebUI":true}`, false},
		{`{"disableWebUI":`, "", false},
	} {
		for path, text := range map[string]string{managed: c.managed, SettingsPath(): c.own} {
			_ = os.Remove(path)
			if text != "" {
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := WebAllowed(); (err == nil) != c.ok {
			t.Errorf("managed %s, own %s: %v", c.managed, c.own, err)
		} else if err != nil && !strings.Contains(err.Error(), "browser UI") {
			t.Errorf("no sentence: %v", err)
		}
	}
}
