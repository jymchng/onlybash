package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// S60-11: `onlybash config` says what confines commands.
func TestConfigShowsSandbox(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_SANDBOX_NETWORK", "")
	t.Chdir(t.TempDir())
	for settings, want := range map[string][]string{
		`{}`: {"sandbox off", "sandboxNetwork false · network: not restricted (local executor)"},
		`{"executor":"docker","sandboxNetwork":true}`: {"sandbox docker container", "sandboxNetwork true · network: on"},
	} {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
		got := configText(t)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: no %q in\n%s", settings, w, got)
			}
		}
	}
}

// configText is the output of `onlybash config` with runs of spaces joined.
func configText(t *testing.T) string {
	t.Helper()
	var out, errb bytes.Buffer
	if code := runConfig(nil, &out, &errb); code != 0 {
		t.Fatalf("config: %d %s", code, errb.String())
	}
	var b strings.Builder
	for _, l := range strings.Split(out.String(), "\n") {
		b.WriteString(strings.Join(strings.Fields(l), " ") + "\n")
	}
	return b.String()
}
