// Package daemon runs one OnlyBash server per user (per OnlyBash home), the
// way Claude Code runs its background service: every `onlybash` client finds
// it through a lock file, starts it on demand, and it exits on its own when
// no client has talked to it and no task has run for a while.
//
//	~/.onlybash/daemon.lock          {pid, version, url, startedAt, origin, spawnedBy, launchTarget}
//	~/.onlybash/daemon/control.key   bearer token (0600); the API rejects requests without it
//	~/.onlybash/daemon.log           the daemon's log
//
// The server listens on a random loopback port, so several users on one
// machine each get their own daemon, and the control key keeps other local
// users from driving it (an agent runs shell commands as its owner).
package daemon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// Lock is the daemon.lock file.
type Lock struct {
	PID       int       `json:"pid"`
	Version   string    `json:"version"`
	URL       string    `json:"url"`
	StartedAt time.Time `json:"startedAt"`
	// Socket is where it listens as well, "" without one: there it can tell
	// who connects, also through a tunnel of SSH.
	Socket       string  `json:"socket,omitempty"`
	Origin       string  `json:"origin"` // "transient": started on demand
	SpawnedBy    Spawner `json:"spawnedBy"`
	LaunchTarget string  `json:"launchTarget"` // the binary that runs it
	// BuildID identifies the binary itself (PRD-052): development builds
	// all say "dev", so they are told apart by this.
	BuildID string `json:"buildId,omitempty"`
	// Network is its proxy and certificate variables as netenv.InUse shows
	// them, so without passwords; nil: written by a version without it.
	Network map[string]string `json:"network"`
	// Telemetry is what it exports and to which host, without keys; "" when
	// nothing.
	Telemetry string `json:"telemetry,omitempty"`
	// Holds: it holds the home as long as it lives (see Manager.Hold).
	Holds bool `json:"holds,omitempty"`
}

// BuildID is a short hash of the binary at path ("" when unreadable).
func BuildID(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Stale reports whether a daemon described by lock runs a different build
// from this one (version, and buildID for development builds). A lock that
// records no build id is compared by version only. buildID reads the whole
// binary, so it is called only when the answer depends on it.
func Stale(lock *Lock, version string, buildID func() string) bool {
	if lock == nil {
		return false
	}
	if lock.Version != version {
		return true
	}
	if version != "dev" || lock.BuildID == "" {
		return false
	}
	id := buildID()
	return id != "" && lock.BuildID != id
}

// Spawner records which client started the daemon.
type Spawner struct {
	Label string `json:"label"`
	Cwd   string `json:"cwd"`
	PID   int    `json:"pid"`
}

// Manager finds, starts and stops the daemon for one home.
type Manager struct {
	Home    string // ~/.onlybash
	Version string // this binary's version, recorded by the daemon it starts
	Exe     string // binary to launch; os.Executable() when empty
	// Notice hears what the person should know about the last daemon when the
	// next one starts, and that a client waits for it. Optional.
	Notice func(string)
}

//go:noinline
func (m Manager) dir() string { return filepath.Join(m.Home, "daemon") }

// Listen opens the daemon's own socket, daemon/api.sock in its home: only on
// Linux, which tells who connects, and only for the one that holds the home. It
// is nil where that is not possible; the port is there in any case.
func (m Manager) Listen() net.Listener {
	path := filepath.Join(m.Home, "daemon", "api.sock")
	if runtime.GOOS != "linux" || len(path) > 100 { // of 107 for a socket
		return nil
	}
	_ = os.Remove(path) // of a daemon that was killed
	l, err := net.Listen("unix", path)
	if err == nil {
		err = os.Chmod(path, 0o600)
	}
	if err != nil {
		slog.Warn("the daemon has only its port", "err", err)
		if l != nil {
			_ = l.Close()
		}
		return nil
	}
	return l
}

// LockPath is daemon.lock.
//
//go:noinline
func (m Manager) LockPath() string { return filepath.Join(m.Home, "daemon.lock") }

// KeyPath is the control key.
func (m Manager) KeyPath() string { return filepath.Join(m.dir(), "control.key") }

// LogPath is the daemon log.
//
//go:noinline
func (m Manager) LogPath() string { return filepath.Join(m.Home, "daemon.log") }

func (m Manager) startLockPath() string { return filepath.Join(m.dir(), "starting") }

// ControlKey returns the control key, creating it on first use.
func (m Manager) ControlKey() (string, error) {
	read := func() string {
		b, _ := disk.ReadFile(m.KeyPath())
		if key := strings.TrimSpace(string(b)); len(key) >= 32 {
			return key
		}
		return ""
	}
	if key := read(); key != "" {
		return key, nil
	}
	if err := os.MkdirAll(m.dir(), 0o700); err != nil {
		return "", disk.Explain(err)
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	key := hex.EncodeToString(buf)
	f, err := os.OpenFile(m.KeyPath(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		// Another client created it first; use theirs, once it is written.
		for range 20 {
			if key := read(); key != "" {
				return key, nil
			}
			time.Sleep(10 * time.Millisecond)
		}
		// Cut short, by a full disk or a crash: no daemon runs with it.
		return key, disk.Replace(m.KeyPath(), []byte(key+"\n"), 0o600)
	}
	if err != nil {
		return "", disk.Explain(err)
	}
	_, err = f.WriteString(key + "\n")
	if err := errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(m.KeyPath())
		return "", disk.Explain(err)
	}
	return key, nil
}

// checkWritable reports a home the daemon could not keep anything in. It
// would not start, and could not even write to its log why.
func (m Manager) checkWritable() error {
	if err := m.notMine(os.Getuid()); err != nil {
		return err
	}
	p := filepath.Join(m.dir(), "writable")
	defer os.Remove(p)
	err := disk.Replace(p, make([]byte, 8<<10), 0o600)
	if reason, remedy := disk.Why(err); reason != "" {
		return errs.Errorf("OnlyBash cannot start, it has to save things in %s: %s; %s and try again", m.dir(), reason, remedy)
	}
	return err
}

// ReadLock returns the lock file, if present.
func (m Manager) ReadLock() (*Lock, error) {
	b, err := disk.ReadFile(m.LockPath())
	if err != nil {
		return nil, err
	}
	var l Lock
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// WriteLock records a running daemon; the daemon calls it once listening.
func (m Manager) WriteLock(l Lock) error {
	if err := os.MkdirAll(m.Home, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return disk.Replace(m.LockPath(), append(b, '\n'), 0o600)
}

// RemoveLock deletes the lock if it still names pid.
func (m Manager) RemoveLock(pid int) {
	if l, err := m.ReadLock(); err == nil && l.PID == pid {
		_ = disk.Remove(m.LockPath())
	}
}

// Status describes the daemon.
type Status struct {
	Lock    *Lock
	Running bool // the API answers with our key
	slow    bool // something took the question and did not answer in time
}

// Status reads the lock and probes the daemon.
func (m Manager) Status(ctx context.Context) Status {
	l, err := m.ReadLock()
	if err != nil || l.PID == 0 || !m.lives(l) {
		return Status{}
	}
	st := Status{Lock: l}
	key, _ := m.ControlKey()
	hctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	// /healthz is open; /v1/runtime/info proves the key is accepted.
	if _, err := client.New(l.URL, client.WithToken(key)).RuntimeInfo(hctx); err == nil {
		st.Running = true
	} else {
		st.slow = hctx.Err() != nil && ctx.Err() == nil
	}
	return st
}

// connectWait is how long a client waits for a daemon that starts, or that lives
// and does not answer.
const connectWait = 20 * time.Second

// Connect returns a client for the running daemon, starting it if needed.
// Concurrent callers (two `onlybash` launched together) share one daemon:
// a start lock lets exactly one of them spawn it while the others wait.
func (m Manager) Connect(ctx context.Context, label string) (*client.Client, *Lock, error) {
	key, err := m.ControlKey()
	if err != nil {
		return nil, nil, errs.Errorf("daemon control key: %w", err)
	}
	start := time.Now()
	deadline := start.Add(connectWait)
	checked, told := false, false
	for {
		st := m.Status(ctx)
		if st.Running {
			if now, err := m.ControlKey(); err == nil {
				key = now // the daemon may have put its own back
			}
			return client.New(st.Lock.URL, client.WithToken(key)), st.Lock, nil
		}
		if st.Lock != nil && (st.Lock.Holds || st.slow) {
			// It lives and is slow: the computer is overloaded, or the daemon
			// ends and saves. A second one would work on the same files.
			if !told && time.Since(start) > 3*time.Second {
				told = true
				m.notice("The OnlyBash daemon is slow to answer; waiting for it")
			}
			if time.Now().After(deadline) {
				return nil, nil, errs.Errorf("the OnlyBash daemon (process %d) runs, but has not answered for %d s: the computer is overloaded, or the daemon hangs. Try again in a moment; `onlybash restart` ends it and starts another", st.Lock.PID, int(connectWait.Seconds()))
			}
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(150 * time.Millisecond):
			}
			continue
		}
		if !checked {
			if err := m.checkWritable(); err != nil {
				return nil, nil, err
			}
			checked = true
		}
		if release, ok := m.tryStartLock(); ok {
			exited, from, err := m.spawn(label)
			if err == nil {
				err = m.waitRunning(ctx, deadline, exited, from)
			}
			release()
			if err != nil {
				return nil, nil, err
			}
			continue
		}
		if time.Now().After(deadline) {
			return nil, nil, m.startError(math.MaxInt64)
		}
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// tryStartLock takes the start mutex; a holder that died leaves a stale
// file, which the next caller removes (after 30 s when it names no process).
func (m Manager) tryStartLock() (func(), bool) {
	_ = os.MkdirAll(m.dir(), 0o700)
	p := m.startLockPath()
	if fi, err := os.Stat(p); err == nil && (time.Since(fi.ModTime()) > 30*time.Second || holderDied(p)) {
		_ = os.Remove(p)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, false
	}
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
	_ = f.Close()
	return func() { _ = disk.Remove(p) }, true
}

// WhileStopped calls f when no daemon runs, and keeps one from starting
// meanwhile. With one running it does nothing.
func (m Manager) WhileStopped(ctx context.Context, f func() error) error {
	if _, err := os.Stat(m.dir()); errors.Is(err, fs.ErrNotExist) {
		return nil // there never was one
	}
	for deadline := time.Now().Add(20 * time.Second); ; {
		if release, ok := m.tryStartLock(); ok {
			defer release()
			if m.Status(ctx).Lock != nil {
				return nil
			}
			return f()
		}
		if m.Status(ctx).Running {
			return nil
		}
		if time.Now().After(deadline) {
			return errs.Errorf("a daemon is starting and does not get ready (%s)", m.startLockPath())
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func holderDied(path string) bool {
	b, err := disk.ReadFile(path)
	pid, perr := strconv.Atoi(strings.TrimSpace(string(b)))
	return err == nil && perr == nil && !alive(pid)
}

func (m Manager) notice(text string) {
	if m.Notice != nil {
		m.Notice(text)
	}
}

// spawn starts the daemon. exited closes when that process ends; from is
// where its part of the log begins.
func (m Manager) spawn(label string) (exited <-chan struct{}, from int64, err error) {
	exe := m.Exe
	if exe == "" {
		if exe, err = os.Executable(); err != nil {
			return nil, 0, err
		}
	}
	// Before the next daemon replaces the last one's traces.
	if e := m.noteEnding(); e != nil {
		m.notice(e.String())
	}
	logf, err := os.OpenFile(m.LogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = logf.Close() }()
	if fi, serr := logf.Stat(); serr == nil {
		from = fi.Size()
	}
	// The daemon logs to its standard output. Only the Go runtime writes to
	// the other, when it dies (see StderrPath).
	errf, err := os.OpenFile(m.StderrPath(), os.O_CREATE|os.O_APPEND|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = errf.Close() }()
	cwd, _ := os.Getwd()
	cmd := exec.Command(exe, "server", "--daemon")
	cmd.Dir = m.Home
	cmd.Stdout, cmd.Stderr = logf, errf
	cmd.Env = append(os.Environ(),
		"ONLYBASH_HOME="+m.Home,
		"ONLYBASH_DAEMON_SPAWNER="+fmt.Sprintf("%s|%d|%s", label, os.Getpid(), cwd))
	cmd.Env = append(cmd.Env, account.Env()...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return nil, 0, errs.Errorf("start daemon: %w", err)
	}
	done := make(chan struct{})
	go func() {
		// A daemon that dies before this program does must not stay behind
		// as a zombie, which looks alive.
		_ = cmd.Wait()
		close(done)
	}()
	return done, from, nil
}

// startPoll is how often a new daemon is looked for: until it has written its
// lock that is one read of a file. The person waits for it.
const startPoll = 5 * time.Millisecond

func (m Manager) waitRunning(ctx context.Context, deadline time.Time, exited <-chan struct{}, from int64) error {
	for time.Now().Before(deadline) {
		if m.Status(ctx).Running {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-exited:
			// It also ends, content, when it finds another daemon running.
			if m.Status(ctx).Running {
				return nil
			}
			return m.startError(from)
		case <-time.After(startPoll):
		}
	}
	return m.startError(from)
}

// Stop terminates the daemon and waits for it to exit. It reports whether
// one was running. Running tasks are cancelled; their state is kept.
func (m Manager) Stop(ctx context.Context) (bool, error) {
	m.noteEnding() // the lock is what tells of a crash
	l, err := m.ReadLock()
	if err != nil || l.PID == 0 || !m.lives(l) {
		_ = disk.Remove(m.LockPath())
		return false, nil
	}
	if err := terminate(l.PID); err != nil {
		return false, err
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) && alive(l.PID) {
		select {
		case <-ctx.Done():
			return true, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	if alive(l.PID) {
		return true, errs.Errorf("the daemon (process %d) did not end within 15 s. It may still be saving: try again in a moment. If it hangs, end it with `kill -9 %d`; the next one puts back what it had shown", l.PID, l.PID)
	}
	m.RemoveLock(l.PID)
	return true, nil
}

// Restart stops the daemon and starts a fresh one, so it picks up a new
// binary, settings or credentials.
func (m Manager) Restart(ctx context.Context, label string) (*Lock, error) {
	if _, err := m.Stop(ctx); err != nil {
		return nil, err
	}
	_, l, err := m.Connect(ctx, label)
	return l, err
}

// SpawnerFromEnv decodes ONLYBASH_DAEMON_SPAWNER for the lock file.
func SpawnerFromEnv() Spawner {
	parts := strings.SplitN(os.Getenv("ONLYBASH_DAEMON_SPAWNER"), "|", 3)
	sp := Spawner{Label: "onlybash"}
	if len(parts) == 3 {
		sp.Label, sp.Cwd = parts[0], parts[2]
		_, _ = fmt.Sscanf(parts[1], "%d", &sp.PID)
	}
	return sp
}
