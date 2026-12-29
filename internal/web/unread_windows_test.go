package web

import (
	"syscall"
	"testing"
	"time"
)

// Windows refuses to open a file that another program holds alone.
func TestListInUse(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	name, err := syscall.UTF16PtrFromString(l.devices.path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, func() { _ = syscall.CloseHandle(h) })
	l.devices.mu.Lock()
	l.devices.stamp = nil // so that it is read again
	l.devices.mu.Unlock()
	if st, body := b.do("GET", "/web/me", nil, nil); st != 200 {
		t.Errorf("%d %s", st, body)
	}
}
