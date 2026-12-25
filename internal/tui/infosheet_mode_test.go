package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The two modes have a row each, under the name of what they set (card #253).
func TestConfigTabNamesBothModes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for _, c := range []struct{ settings, perm, autonomy string }{
		{`{}`, "auto (default)", "autonomous (default)"},
		{`{"mode":"guided","permissions":{"defaultMode":"plan"}}`, "plan", "guided"},
	} {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(c.settings), 0o600); err != nil {
			t.Fatal(err)
		}
		var got []string
		m := newModel(plainOpts())
		m.height = 80
		m.openInfo("Config")
		for _, l := range m.configTab(100) {
			got = append(got, strings.Join(strings.Fields(strings.Trim(stripANSI(l), "❯ ")), " "))
		}
		all := strings.Join(got, "\n")
		for _, want := range []string{"Default permission mode: ‹ " + c.perm, "Autonomy mode: " + c.autonomy} {
			if !strings.Contains(all, want) {
				t.Errorf("%s: no %q in\n%s", c.settings, want, all)
			}
		}
	}
}
