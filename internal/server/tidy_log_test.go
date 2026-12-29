package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustMake(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The daemon's log keeps its end and does not grow without limit, while the
// daemon goes on writing to it.
func TestBoundLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	mustMake(t, err)
	defer f.Close()
	write := func(s string) {
		_, err := f.WriteString(s)
		mustMake(t, err)
	}
	write(strings.Repeat("a", 90) + "0123456789")
	mustMake(t, boundLog(path, 100))
	if b, _ := os.ReadFile(path); len(b) != 100 {
		t.Fatal("cut too early")
	}
	write("the end")
	mustMake(t, boundLog(path, 10))
	write("next")
	if b, _ := os.ReadFile(path); string(b) != "next" {
		t.Errorf("the log: %q", b)
	}
	if b, _ := os.ReadFile(path + ".1"); string(b) != "789the end" {
		t.Errorf("kept: %q", b)
	}
}
