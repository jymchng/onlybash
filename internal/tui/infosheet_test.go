package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// S60-11: the settings sheet says what really confines commands. It used to
// show the network as on when unset, though the default is off and the local
// executor ignores it.
func TestSettingsSheetSandboxRows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_SANDBOX_NETWORK", "")
	t.Chdir(t.TempDir())
	for settings, want := range map[string][2]string{
		`{}`:                        {"off", "not restricted (local executor)"},
		`{"sandboxNetwork": false}`: {"off", "not restricted (local executor)"},
		`{"executor":"docker"}`:     {"docker container", "off"},
		`{"executor":"docker","sandboxNetwork":true}`:            {"docker container", "on"},
		`{"sandbox":{"mode":"workspace-write"}}`:                 {"workspace-write", "off"},
		`{"sandbox":{"mode":"read-only"},"sandboxNetwork":true}`: {"read-only", "on"},
		`{"sandbox":{"mode":"read-only"},"executor":"docker"}`:   {"docker container", "off"},
		`{"sandbox":{"enabled":true}}`:                           {"workspace-write", "off"}, // Claude Code's (card #393)
		`{"sandbox":{"enabled":false}}`:                          {"off", "not restricted (local executor)"},
	} {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
		assertSheetRows(t, settings, want)
	}
}

func assertSheetRows(t *testing.T, settings string, want [2]string) {
	t.Helper()
	got := [2]string{}
	m := newModel(plainOpts())
	m.height = 80
	m.openInfo("Config")
	for _, l := range m.configTab(100) {
		l = strings.TrimSpace(stripANSI(l))
		if v, ok := strings.CutPrefix(l, "Sandbox:"); ok {
			got[0] = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(l, "Network:"); ok {
			got[1] = strings.TrimSpace(v)
		}
	}
	if got != want {
		t.Errorf("%s: sheet says %q, want %q", settings, got, want)
	}
}
