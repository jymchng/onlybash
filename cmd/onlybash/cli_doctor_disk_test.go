package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorSaysWhatTakesRoom(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for name, size := range map[string]int64{
		"sessions/ses_a/events.jsonl": 30 << 20, "sessions/ses_b/events.jsonl": 1 << 20, "sessions/_unassigned/events.jsonl": 1,
		"daemon.log": 2 << 20, "daemon/state.json": 5 << 10, "settings-other": 1 << 10,
	} {
		path := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(size); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	var out strings.Builder
	issues := printDisk(&out, home, home, 20<<20)
	for _, want := range []string{"33.0 MB in " + home, "31.0 MB conversations (2 with", "2.0 MB logs: bounded", "5.0 kB list of conversations", "1.0 kB other files"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	if len(issues) != 1 || !strings.Contains(issues[0], "cleanupPeriodDays") {
		t.Errorf("issues %q", issues)
	}
}
