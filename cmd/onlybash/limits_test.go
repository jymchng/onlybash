package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Card #393: check and doctor name a restriction without effect, and an
// OnlyBash older than the managed settings ask for starts no conversation.
func TestLimitsInCheckAndDoctor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	managed := filepath.Join(home, "managed.json")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", managed)
	t.Chdir(t.TempDir())
	path := filepath.Join(home, "settings.json")
	if err := os.WriteFile(path, []byte(`{"provider":"fake","requiredMaximumVersion":"1.0.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"config", "check"}, {"doctor"}} {
		var out bytes.Buffer
		runCLI(args, &out, &out)
		if !strings.Contains(out.String(), "requiredMaximumVersion in "+path+" has no effect in OnlyBash. ") {
			t.Errorf("%v: %s", args, out.String())
		}
	}
	old := version
	version = "0.8.1"
	t.Cleanup(func() { version = old })
	for want, starts := range map[string]bool{"0.8.2": false, "0.8.1": true, "x": true} {
		if err := os.WriteFile(managed, []byte(`{"requiredMinimumVersion":"`+want+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if old := tooOld(&out); old == starts || old != strings.Contains(out.String(), "asks for "+want) {
			t.Errorf("%s: %t %s", want, old, out.String())
		}
	}
	var out bytes.Buffer
	if err := os.WriteFile(managed, []byte(`{"requiredMinimumVersion":"0.9.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := runCLI([]string{"-p", "hi"}, &out, &out); code != exitError || !strings.Contains(out.String(), "onlybash update") {
		t.Errorf("-p started: %d %s", code, out.String())
	}
}
