package web

import (
	"os"
	"strings"
	"testing"
)

// A list of devices that cannot be read lets nobody in, but says nothing
// about who is signed in: a page that hears 401 throws its key away.
func TestListThatCannotBeRead(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	good, err := os.ReadFile(l.devices.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.devices.path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, body := b.do("GET", "/web/me", nil, nil); st != 503 || strings.Contains(body, l.devices.path) {
		t.Errorf("while it cannot be read: %d %s", st, body)
	}
	if err := os.WriteFile(l.devices.path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if st, body := b.do("GET", "/web/me", nil, nil); st != 200 {
		t.Errorf("after it: %d %s", st, body)
	}
}

// A sign-out that could not be written down is not one.
func TestSignOutThatFails(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	lock := l.devices.path + ".lock" // another program has the list
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if st, body := b.do("POST", "/web/sign-out", struct{}{}, nil); st != 500 || !strings.Contains(body, "still signed in") {
		t.Errorf("%d %s", st, body)
	}
	if st, _ := b.do("GET", "/web/me", nil, nil); st != 200 {
		t.Errorf("after it failed: %d", st)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if st, body := b.do("POST", "/web/sign-out", struct{}{}, nil); st != 204 {
		t.Errorf("the second time: %d %s", st, body)
	}
	if st, _ := b.do("GET", "/web/me", nil, nil); st != 401 {
		t.Errorf("signed out: %d", st)
	}
}
