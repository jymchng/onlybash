package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Of what a kill or another version can leave, the mode that allows least
// counts, and only the session's own notes go away.
func TestModeNotes(t *testing.T) {
	n := modeNotes{noteFiles{filepath.Join(t.TempDir(), "modes")}}
	if got, err := n.read(); err != nil || len(got) != 0 {
		t.Fatalf("no folder: %v, %v", got, err)
	}
	for id, m := range map[string]core.PermissionMode{"ses_a": core.PermAuto, "ses_a/b": core.PermPlan, "ses_ab": core.PermBypass} {
		if err := n.keep(id, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"ses_a@plan", "ses_ab@ofTomorrow", "junk"} {
		if err := os.WriteFile(filepath.Join(n.files.dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := n.read()
	if err != nil || len(got) != 3 || got["ses_a"] != core.PermPlan || got["ses_a/b"] != core.PermPlan || got["ses_ab"] != core.PermManual {
		t.Fatalf("%v, %v", got, err)
	}
	if err := n.keep("ses_a", core.PermManual); err != nil {
		t.Fatal(err)
	}
	n.drop("ses_ab")
	if got, _ = n.read(); len(got) != 2 || got["ses_a"] != core.PermManual {
		t.Fatalf("%v", got)
	}
}
