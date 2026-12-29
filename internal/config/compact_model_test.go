package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Card #504: /autocompact said "for claude-…" and changed every model, and what
// Claude Code had saved for a model did nothing.
func TestAutoCompactWindowOfAModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	managed := filepath.Join(t.TempDir(), "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	for _, k := range []string{"ONLYBASH_AUTOCOMPACT_TOKENS", "ONLYBASH_AUTO_COMPACT_WINDOW", "ONLYBASH_AUTOCOMPACT_PCT_OVERRIDE", "DISABLE_AUTO_COMPACT", "DISABLE_COMPACT"} {
		t.Setenv(k, "")
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const opus, sonnet = "claude-opus-5-5", "claude-sonnet-5-5"
	want := func(id string, n int, flag ...*Settings) {
		t.Helper()
		if got := AutoCompactWindow(id, flag...); got != n {
			t.Errorf("%s: %d, want %d", id, got, n)
		}
	}
	want(opus, DefaultAutoCompactTokens)
	write(SettingsPath(), `{"autoCompactTokens":500000,"modelSettings":{"claude-opus-5-5":{"effortLevel":"high","autoCompactWindow":200000}}}`)
	want(opus, 200_000)
	want(sonnet, 500_000)
	want("", 500_000)
	want(opus, 700_000, &Settings{AutoCompactTokens: 700_000}) // --autocompact
	if err := SaveAutoCompactWindow(sonnet, 300_000); err != nil {
		t.Fatal(err)
	}
	want(sonnet, 300_000)
	want(opus, 200_000)
	if err := SaveAutoCompactWindow(opus, 0); err != nil {
		t.Fatal(err)
	}
	want(opus, DefaultAutoCompactTokens) // auto, beside a number for all
	if b, _ := os.ReadFile(SettingsPath()); !strings.Contains(string(b), `"effortLevel": "high"`) || !strings.Contains(string(b), `"autoCompactTokens": 500000`) {
		t.Errorf("%s", b)
	}
	if err := SaveAutoCompactWindow("", 0); err != nil {
		t.Fatal(err)
	}
	want("gpt-5.6", DefaultAutoCompactTokens)
	write(managed, `{"autoCompactTokens":150000}`)
	want(sonnet, 150_000)
	t.Setenv("ONLYBASH_AUTO_COMPACT_WINDOW", "250k")
	want(sonnet, 250_000)

	var s Settings
	if err := decodeSettings([]byte(`{"modelSettings":{"x":{"autoCompactWindow":"wide"}}}`), &s); err != nil || len(s.Check()) != 1 {
		t.Errorf("%v %v", err, s.Check())
	}
}
