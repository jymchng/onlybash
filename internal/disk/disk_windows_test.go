package disk

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Somebody reads the file at the moment it is replaced or removed.
func TestFileInUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon.lock")
	held := func(after time.Duration) {
		if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(after, func() { _ = f.Close() })
	}
	held(300 * time.Millisecond)
	other := path + ".new"
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, path); !inUse(err) {
		t.Errorf("a plain rename: %v", err)
	}
	if err := Replace(path, []byte("new"), 0o600); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" {
		t.Errorf("%q", b)
	}
	held(300 * time.Millisecond)
	if err := Overwrite(path, []byte("newer"), 0o600); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "newer" {
		t.Errorf("%q", b)
	}
	held(300 * time.Millisecond)
	if err := Remove(path); err != nil {
		t.Error(err)
	}
	// One that stays open is an error, soon.
	held(3 * time.Second)
	start := time.Now()
	if err := Replace(path, []byte("new"), 0o600); err == nil || time.Since(start) > 2500*time.Millisecond {
		t.Errorf("%v after %s", err, time.Since(start))
	}
	time.Sleep(3*time.Second - time.Since(start) + 100*time.Millisecond)
}
