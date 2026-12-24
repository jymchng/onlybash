package disk

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// Attributes, access lists among them, stay.
func TestOverwriteKeepsAttributes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	write(t, path, "old")
	if err := unix.Setxattr(path, "user.note", []byte("mine"), 0); err != nil {
		t.Skip("no attributes here: ", err)
	}
	if err := Overwrite(path, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	want(t, path, "new")
	b := make([]byte, 16)
	if n, err := unix.Getxattr(path, "user.note", b); err != nil || string(b[:n]) != "mine" {
		t.Errorf("%q %v", b[:max(n, 0)], err)
	}
}
