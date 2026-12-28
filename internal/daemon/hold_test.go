package daemon

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Card #479: a daemon that lives and is slow to answer is waited for. A second one
// on the same home would overwrite its list of conversations.
func TestASlowDaemonIsNotDoubled(t *testing.T) {
	m := Manager{Home: t.TempDir()}
	t.Setenv("ONLYBASH_HOME", m.Home)
	ready := time.Now().Add(2500 * time.Millisecond) // more than one question's patience
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Until(ready)):
			_, _ = w.Write([]byte("{}"))
		}
	}))
	defer s.Close()
	if err := m.WriteLock(Lock{PID: os.Getpid(), URL: s.URL, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	_, l, err := m.Connect(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if l.PID != os.Getpid() {
		if p, err := os.FindProcess(l.PID); err == nil {
			_ = p.Kill()
		}
		t.Fatal("a second daemon was started")
	}
}

// One daemon holds a home; the next one waits for the end of the last, and does not
// wait for one that answers.
func TestOneDaemonHoldsTheHome(t *testing.T) {
	m := Manager{Home: t.TempDir()}
	l := Lock{PID: os.Getpid(), URL: "http://127.0.0.1:1", Holds: true}
	if m.Held() || m.lives(&l) {
		t.Fatal("held by nobody: another program has the process id")
	}
	release, err := m.Hold(t.Context())
	if err != nil || !m.Held() || !m.lives(&l) {
		t.Fatal(err)
	}
	time.AfterFunc(600*time.Millisecond, release) // it has saved
	next, err := m.Hold(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer next()

	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) }))
	defer s.Close()
	l.URL = s.URL
	if err := m.WriteLock(l); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := m.Hold(t.Context()); !errors.Is(err, ErrHeld) || time.Since(start) > holdWait/2 {
		t.Fatalf("%v after %s", err, time.Since(start))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.Hold(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// The files that lead to a daemon come back when something takes or damages them.
func TestADaemonKeepsItsLockAndKey(t *testing.T) {
	m := Manager{Home: t.TempDir()}
	key, err := m.ControlKey()
	if err != nil {
		t.Fatal(err)
	}
	l := Lock{PID: os.Getpid(), URL: "http://127.0.0.1:1"}
	if err := m.WriteLock(l); err != nil {
		t.Fatal(err)
	}
	remove := m.KeepLock(l, key, 5*time.Millisecond)
	for _, damage := range []func(string) error{os.Remove, func(p string) error { return os.WriteFile(p, []byte(`{"pi`), 0o600) }} {
		for _, p := range []string{m.LockPath(), m.KeyPath()} {
			if err := damage(p); err != nil {
				t.Fatal(err)
			}
		}
		back := func() bool {
			now, _ := os.ReadFile(m.KeyPath())
			got, err := m.ReadLock()
			return err == nil && got.PID == l.PID && strings.TrimSpace(string(now)) == key
		}
		for deadline := time.Now().Add(10 * time.Second); !back(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("not written again")
			}
		}
	}
	remove()
	if _, err := os.Stat(m.LockPath()); !os.IsNotExist(err) {
		t.Fatal("the lock file stays after the end")
	}
}
