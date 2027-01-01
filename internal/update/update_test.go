package update

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		tag, cur string
		want     bool
	}{
		{"v0.8.14", "v0.8.13", true},
		{"v0.8.13", "v0.8.13", false},
		{"v0.9.0", "0.8.99", true},
		{"v0.8.12", "v0.8.13", false},
		{"v0.8.14", "dev", true},
		{"garbage", "v0.1.0", false},
		{"v1.0.0", "v0.8.13-dev", true},
	}
	for _, c := range cases {
		if got := Newer(c.tag, c.cur); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.tag, c.cur, got)
		}
	}
}

// Card #209: an update that is killed, or that runs out of disk space, leaves
// a program that starts. rename stops at its n-th call, as a kill would.
func TestReplaceKilledLeavesAProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows cannot replace a running program in one step")
	}
	defer func() { rename = os.Rename }()
	for n := 1; ; n++ {
		exe := filepath.Join(t.TempDir(), "onlybash")
		if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
		calls := 0
		rename = func(from, to string) error {
			if calls++; calls == n {
				panic("killed")
			}
			return os.Rename(from, to)
		}
		killed := func() (killed bool) {
			defer func() { killed = recover() != nil }()
			if err := replace(exe, []byte("new")); err != nil {
				t.Fatal(err)
			}
			return false
		}()
		b, err := os.ReadFile(exe)
		if err != nil || killed && string(b) != "old" || !killed && string(b) != "new" {
			t.Fatalf("killed at rename %d (%v): %q %v", n, killed, b, err)
		}
		if !killed {
			return
		}
	}
}

func TestReplaceFailedKeepsTheProgram(t *testing.T) {
	defer func() { rename = os.Rename }()
	dir := t.TempDir()
	exe, left := filepath.Join(dir, "onlybash"), filepath.Join(dir, ".onlybash-new-1")
	for _, p := range []string{exe, left} {
		if err := os.WriteFile(p, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	hourAgo := time.Now().Add(-2 * time.Hour) // what a killed update left
	if err := os.Chtimes(left, hourAgo, hourAgo); err != nil {
		t.Fatal(err)
	}
	rename = func(from, to string) error {
		if to == exe && strings.Contains(from, "-new-") {
			return errors.New("no")
		}
		return os.Rename(from, to)
	}
	if err := replace(exe, []byte("new")); err == nil {
		t.Fatal("no error")
	}
	files, _ := os.ReadDir(dir)
	if b, err := os.ReadFile(exe); err != nil || string(b) != "old" || len(files) != 1 {
		t.Fatalf("%q %v, files %v", b, err, files)
	}
}

// Card #543: when the old program cannot go back to its name either, the error
// says where it is instead of calling it unchanged.
func TestReplaceSaysWhereTheProgramIs(t *testing.T) {
	defer func() { rename = os.Rename }()
	exe := filepath.Join(t.TempDir(), "onlybash.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	rename = func(from, to string) error {
		if to == exe {
			return errors.New("no")
		}
		return os.Rename(from, to)
	}
	err := replaceAs(exe, []byte("new"), true)
	if err == nil || strings.Contains(err.Error(), "unchanged") || !strings.Contains(err.Error(), exe+".old: rename it to onlybash.exe") {
		t.Errorf("%v", err)
	}
	if b, err := os.ReadFile(exe + ".old"); err != nil || string(b) != "old" {
		t.Errorf("%q %v", b, err)
	}
}
