package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Card #543: a program that has the file open for a moment, as a virus scanner
// or Windows itself does, held up no update for longer than that moment; one
// that keeps it open ends the update with a word on what to do.
func TestUpdateWaitsForAFileInUse(t *testing.T) {
	defer func(d time.Duration) { patience = d }(patience)
	dir := t.TempDir()
	exe := filepath.Join(dir, "onlybash.exe")
	hold := func() *os.File { // as os.Open does on Windows: nobody may rename it
		if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(exe)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	holds := func(want string) {
		t.Helper()
		if b, err := os.ReadFile(exe); err != nil || string(b) != want {
			t.Errorf("the program is %q %v, want %q", b, err, want)
		}
	}

	f := hold()
	time.AfterFunc(1500*time.Millisecond, func() { _ = f.Close() })
	if err := replaceAs(exe, []byte("new"), true); err != nil {
		t.Errorf("held for a moment: %v", err)
	}
	holds("new")

	patience = 200 * time.Millisecond
	f = hold()
	err := replaceAs(exe, []byte("new"), true)
	_ = f.Close()
	if err == nil {
		t.Fatal("held all the time: no error")
	}
	for _, part := range []string{"has a file of OnlyBash open", exe + " is unchanged", "Run onlybash update again"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("%q does not say %q", err, part)
		}
	}
	holds("old")
	if left, _ := filepath.Glob(filepath.Join(dir, ".onlybash-new-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}
