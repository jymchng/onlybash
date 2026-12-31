package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/memory"
)

// holdWait is how long a new daemon waits for the one before it to have saved
// everything: that one takes its lock file away first, so that no client comes.
const holdWait = 15 * time.Second

func (m Manager) holdPath() string { return filepath.Join(m.dir(), "running") }

// Hold makes this process the only daemon of its home until release, or until it
// ends, however it ends. Two of them would each write the list of conversations
// that they know, and the other's would be gone. The error is ErrHeld when another
// one answers, or does not end within holdWait.
func (m Manager) Hold(ctx context.Context) (release func(), err error) {
	if err := os.MkdirAll(m.dir(), 0o700); err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(holdWait); ; {
		once, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		release, err = memory.LockFile(once, m.holdPath())
		cancel()
		if err == nil || !errors.Is(err, context.DeadlineExceeded) {
			return release, err
		}
		if m.Status(ctx).Running || time.Now().After(deadline) {
			return nil, ErrHeld
		}
	}
}

// ErrHeld is the error of a second daemon.
var ErrHeld = errors.New("another daemon works here")

// LockCheck is how often a daemon looks for the files that lead to it.
const LockCheck = 2 * time.Second

// KeepLock writes the lock file and the key of this daemon again when they are
// gone or damaged: no client would find it, and none could start another. The
// function it returns takes the lock file away.
func (m Manager) KeepLock(l Lock, key string, every time.Duration) (remove func()) {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			}
			if _, err := m.ReadLock(); err != nil {
				_ = m.WriteLock(l) // or in a moment
			}
			if b, _ := disk.ReadFile(m.KeyPath()); strings.TrimSpace(string(b)) != key {
				_ = disk.Replace(m.KeyPath(), []byte(key+"\n"), 0o600)
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		m.RemoveLock(l.PID)
	}
}

// Held reports whether a daemon holds the home. One of a version before this does
// not.
func (m Manager) Held() bool {
	if _, err := os.Stat(m.holdPath()); err != nil {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // one try
	release, err := memory.LockFile(ctx, m.holdPath())
	if err == nil {
		release()
		return false
	}
	return errors.Is(err, context.Canceled)
}

// lives reports whether the daemon that wrote l runs. Its process id alone does not
// tell: after a restart of the computer another program may have it.
func (m Manager) lives(l *Lock) bool { return alive(l.PID) && (!l.Holds || m.Held()) }
