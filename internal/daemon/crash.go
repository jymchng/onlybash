package daemon

// How the last daemon ended. A daemon that stops as it should removes its
// lock; one that crashed or was killed leaves it, with the id of a process
// that is gone. Whoever starts the next one records that first.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// Ending is a daemon that ended without being asked to.
type Ending struct {
	_       [0]func()
	PID     int       `json:"pid"`
	Version string    `json:"version"`
	Started time.Time `json:"started"`
	// At is when it was last known to work.
	At time.Time `json:"at"`
	// Reason is the crash's own, empty when the process was just gone.
	Reason string `json:"reason,omitempty"`
	// Log is the file to look at.
	Log string `json:"log"`
	// Told is set once the next daemon has marked what it interrupted.
	Told bool `json:"told,omitempty"`
}

// Why is the sentence for the person.
func (e Ending) Why() string {
	if e.Reason != "" {
		return "The OnlyBash daemon crashed."
	}
	return "The OnlyBash daemon ended without warning: it was killed, or the computer stopped or ran out of memory."
}

// String is Why with the log to look at.
func (e Ending) String() string { return e.Why() + " Log: " + e.Log }

// CrashDir holds the crash logs.
func (m Manager) CrashDir() string { return filepath.Join(m.Home, "crashes") }

// StderrPath is where the Go runtime writes as the daemon dies. It can hold
// private text, so the next start cleans it into a crash log and empties it.
func (m Manager) StderrPath() string { return filepath.Join(m.dir(), "stderr") }

func (m Manager) endingPath() string { return filepath.Join(m.dir(), "last-ending.json") }

// died reports a daemon that is gone but left its lock.
func (m Manager) died() (*Lock, bool) {
	l, err := m.ReadLock()
	return l, err == nil && l.PID != 0 && !m.lives(l)
}

// LastEnding is the most recent daemon that ended without being asked to, or
// nil. It records one that nobody has noticed yet.
func (m Manager) LastEnding() *Ending {
	if e := m.noteEnding(); e != nil {
		return e
	}
	return m.readEnding()
}

// noteEnding records how the daemon named in the lock died, once.
func (m Manager) noteEnding() *Ending {
	l, died := m.died()
	if !died {
		return nil
	}
	if e := m.readEnding(); e != nil && e.PID == l.PID && e.Started.Equal(l.StartedAt) {
		return e
	}
	e := Ending{PID: l.PID, Version: l.Version, Started: l.StartedAt, At: l.StartedAt, Log: m.LogPath()}
	for _, p := range []string{m.LogPath(), m.StderrPath(), filepath.Join(m.dir(), "state.json"), filepath.Join(m.dir(), "state.json.journal")} {
		if fi, err := os.Stat(p); err == nil && fi.ModTime().After(e.At) {
			e.At = fi.ModTime().UTC()
		}
	}
	if raw, err := disk.ReadFile(m.StderrPath()); err == nil {
		if reason, stack, ok := crash.Clean(string(raw)); ok {
			e.Reason = reason
			if p := (&crash.Log{Dir: m.CrashDir(), Version: l.Version}).Write("the daemon", reason, stack); p != "" {
				e.Log = p
			}
		}
		_ = os.Truncate(m.StderrPath(), 0)
	}
	m.saveEnding(e)
	return &e
}

func (m Manager) readEnding() *Ending {
	b, err := disk.ReadFile(m.endingPath())
	if err != nil {
		return nil
	}
	var e Ending
	if json.Unmarshal(b, &e) != nil {
		return nil
	}
	return &e
}

func (m Manager) saveEnding(e Ending) {
	if b, err := json.MarshalIndent(e, "", "  "); err == nil {
		_ = os.MkdirAll(m.dir(), 0o700)
		_ = disk.Replace(m.endingPath(), append(b, '\n'), 0o600)
	}
}

// EndingTold records that a daemon has marked what this one interrupted.
func (m Manager) EndingTold(e Ending) {
	e.Told = true
	m.saveEnding(e)
}

// ErrStopped reports a daemon that somebody stopped: it is not started again
// behind their back.
var ErrStopped = errors.New("the OnlyBash daemon was stopped. /restart-daemon or `onlybash restart` starts it again")

// Recover connects to the daemon again after it went away. It starts one only
// when the last one died; it does not undo a stop.
func (m Manager) Recover(ctx context.Context, label string) (*client.Client, error) {
	st := m.Status(ctx)
	for ending, gone := 0, 0; !st.Running && ctx.Err() == nil; st = m.Status(ctx) {
		if st.Lock != nil {
			// It no longer listens but its process is still there: it is
			// ending, and waits for the work it stops.
			if ending++; ending > 80 {
				return nil, errs.Errorf("the OnlyBash daemon (pid %d) does not answer. Log: %s", st.Lock.PID, m.LogPath())
			}
		} else {
			if _, died := m.died(); died {
				break
			}
			if _, err := os.Stat(m.startLockPath()); err == nil {
				break // somebody starts the next one
			}
			// Whoever restarts it starts the next one only when the last
			// process is gone, which is after its lock.
			if gone++; gone > 20 {
				return nil, ErrStopped
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	c, _, err := m.Connect(ctx, label)
	return c, err
}

// lastServerError is the reason in the last "onlybash server: …" line.
func lastServerError(log string) string {
	const mark = "onlybash server: "
	i := strings.LastIndex(log, mark)
	if i < 0 {
		return ""
	}
	line, _, _ := strings.Cut(log[i+len(mark):], "\n")
	return strings.TrimSpace(line)
}

// startError says why a daemon did not start, from what it wrote after
// offset from in the log.
func (m Manager) startError(from int64) error {
	why := ""
	if b, err := disk.ReadFile(m.LogPath()); err == nil && int64(len(b)) > from {
		why = lastServerError(string(b[from:]))
	}
	if why == "" {
		// Before it has its log, it writes to standard error.
		if b, err := disk.ReadFile(m.StderrPath()); err == nil {
			why = lastServerError(string(b))
		}
	}
	if why == "" {
		return errs.Errorf("the OnlyBash daemon did not start. Log: %s", m.LogPath())
	}
	return errs.Errorf("the OnlyBash daemon did not start: %s. Log: %s", why, m.LogPath())
}
