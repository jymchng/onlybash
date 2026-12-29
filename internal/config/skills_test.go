package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSkillOverrides(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	dir := t.TempDir()
	// Claude Code's own choice carries over.
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"), []byte(`{"skillOverrides":{"pdf":"off"},"model":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := SkillOverrides(dir)
	if err != nil || got["pdf"] != "off" {
		t.Fatalf("got %v %v", got, err)
	}
	if err := SetSkillOverrides(dir, map[string]string{"hello": "name-only", "pdf": ""}); err != nil {
		t.Fatal(err)
	}
	got, _ = SkillOverrides(dir)
	if got["hello"] != "name-only" || got["pdf"] != "on" {
		t.Fatalf("after set: %v", got)
	}
	// Back to on: the key goes.
	if err := SetSkillOverrides(dir, map[string]string{"hello": ""}); err != nil {
		t.Fatal(err)
	}
	if got, _ = SkillOverrides(dir); got["hello"] != "" {
		t.Fatalf("hello not cleared: %v", got)
	}
}

// skillOverrides hold however a name's letters are stored.
func TestSkillOverridesByNormalName(t *testing.T) {
	got := byNormalName(map[string]string{"pru\u0308fen": "off", "deploy": "on"})
	if len(got) != 2 || got["pr\u00fcfen"] != "off" || got["deploy"] != "on" {
		t.Errorf("%q", got)
	}
	if got = byNormalName(map[string]string{"pru\u0308fen": "on", "pr\u00fcfen": "off"}); got["pr\u00fcfen"] != "off" {
		t.Errorf("%q", got)
	}
}
