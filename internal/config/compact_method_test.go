package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCompactSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	for _, k := range []string{"ONLYBASH_COMPACT_METHOD", "ONLYBASH_COMPACT_KEEP_TOKENS", "DISABLE_PROMPT_CACHING", "ONLYBASH_DISABLE_PROMPT_CACHING"} {
		t.Setenv(k, "")
	}
	if CompactWarm() || CompactKeepTokens() != 0 {
		t.Fatal("not off by default")
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"compactMethod":"warm","compactKeepTokens":20000}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !CompactWarm() || CompactKeepTokens() != 20000 {
		t.Fatalf("settings not read: %v %d", CompactWarm(), CompactKeepTokens())
	}
	t.Setenv("DISABLE_PROMPT_CACHING", "1")
	if CompactWarm() {
		t.Fatal("warm with caching off")
	}
	t.Setenv("DISABLE_PROMPT_CACHING", "")
	t.Setenv("ONLYBASH_COMPACT_METHOD", "text")
	t.Setenv("ONLYBASH_COMPACT_KEEP_TOKENS", "0")
	if CompactWarm() || CompactKeepTokens() != 0 {
		t.Fatal("the environment does not win")
	}

	var s Settings
	if err := decodeSettings([]byte(`{"compactMethod":"hot","compactKeepTokens":-1}`), &s); err != nil {
		t.Fatal(err)
	}
	if errs := s.Check(); len(errs) != 2 {
		t.Fatalf("errors %v", errs)
	}
}
