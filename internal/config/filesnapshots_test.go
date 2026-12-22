package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileSnapshotsEnabled(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	set := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := func(why string, on bool) {
		t.Helper()
		if got := FileSnapshotsEnabled(project); got != on {
			t.Fatalf("%s: %v", why, got)
		}
	}
	user, shared := filepath.Join(home, "settings.json"), filepath.Join(project, ".onlybash", "settings.json")
	want("default", true)
	set(user, `{"fileCheckpointingEnabled": false}`)
	want("Claude Code's key", false)
	set(user, `{"fileCheckpointingEnabled": false, "fileSnapshots": true}`)
	want("OnlyBash's key wins", true)
	set(shared, `{"fileSnapshots": false}`)
	want("project", false)
	if !FileSnapshotsEnabled("") {
		t.Fatal("another project's setting counted")
	}
	set(filepath.Join(home, "managed.json"), `{"fileSnapshots": true}`)
	want("managed", true)
	t.Setenv("ONLYBASH_DISABLE_FILE_CHECKPOINTING", "1")
	want("environment", false)
}
