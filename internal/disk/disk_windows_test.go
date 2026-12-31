package disk

import (
	"os"
	"path/filepath"
	"syscall"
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

// A folder is deleted while a program that is ending still stands in it: that
// is a handle on the folder which does not let it be deleted.
func TestFolderInUse(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "git-1")
	if err := os.MkdirAll(filepath.Join(dir, "objects"), 0o700); err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); !inUse(err) {
		t.Errorf("a plain RemoveAll: %v", err)
	}
	time.AfterFunc(300*time.Millisecond, func() { _ = syscall.CloseHandle(h) })
	if err := RemoveAll(dir); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("it is left: %v", err)
	}
}

// A file is read at the moment another program replaces it.
func TestReadWhileShut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	shut := func(after time.Duration) {
		var h syscall.Handle
		err := Patiently(func() (err error) { // a virus scanner may look at the file
			h, err = syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, 0, 0)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(after, func() { _ = syscall.CloseHandle(h) })
	}
	regular := func(path string) ([]byte, error) { return ReadRegular(path, 100) }
	for name, read := range map[string]func(string) ([]byte, error){"ReadRegular": regular, "ReadFile": ReadFile} {
		shut(300 * time.Millisecond)
		if b, err := read(path); err != nil || string(b) != "rules" {
			t.Errorf("%s: %q %v", name, b, err)
		}
	}
	// One that stays shut is an error, soon.
	shut(3 * time.Second)
	start := time.Now()
	if _, err := ReadRegular(path, 100); err == nil || time.Since(start) > 2500*time.Millisecond {
		t.Errorf("%v after %s", err, time.Since(start))
	}
	time.Sleep(3*time.Second - time.Since(start) + 100*time.Millisecond)
}
