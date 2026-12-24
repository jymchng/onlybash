package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Every turn reads the settings many times, and hundreds of turns do so at
// once: the fields of Settings are listed once, not at each read.
func TestSettingsKeysListedOnce(t *testing.T) {
	first := keysOf(reflect.TypeFor[Settings]())
	if len(first.names) == 0 || first.types["providers"] == nil {
		t.Fatalf("keys = %v", first.names)
	}
	if n := testing.AllocsPerRun(20, func() { keysOf(reflect.TypeFor[Settings]()) }); n > 1 {
		t.Errorf("asking again makes %.0f allocations", n)
	}
}

// A file that was seen and is gone may be on its way back; reading it again
// must not forget that, nor write down each time that it was seen.
func TestSeenSettingsStayKnown(t *testing.T) {
	path := filepath.Join(t.TempDir(), SettingsFile)
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ok := func([]byte) error { return nil }
	for range 3 {
		if err := readSettled(path, 1, ok); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := readSettled(path, 1, ok); err == nil {
		t.Error("a file that is gone after it was read counts as never there")
	}
}
