package daemon

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestControlKeyStableAndPrivate(t *testing.T) {
	m := Manager{Home: t.TempDir()}
	k1, err := m.ControlKey()
	if err != nil || len(k1) < 32 {
		t.Fatalf("key %q err %v", k1, err)
	}
	k2, _ := m.ControlKey()
	if k1 != k2 {
		t.Fatal("key changed between calls")
	}
	if fi, _ := os.Stat(m.KeyPath()); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

func TestLockRoundTripAndStaleLock(t *testing.T) {
	m := Manager{Home: t.TempDir()}
	l := Lock{PID: os.Getpid(), Version: "v1", URL: "http://127.0.0.1:1", StartedAt: time.Now()}
	if err := m.WriteLock(l); err != nil {
		t.Fatal(err)
	}
	got, err := m.ReadLock()
	if err != nil || got.PID != l.PID || got.URL != l.URL {
		t.Fatalf("lock %+v err %v", got, err)
	}
	// Our pid is alive but nothing answers: not running.
	if st := m.Status(t.Context()); st.Running {
		t.Fatal("reported running with nothing listening")
	}
	m.RemoveLock(l.PID + 1) // someone else's: kept
	if _, err := m.ReadLock(); err != nil {
		t.Fatal("removed a lock naming another pid")
	}
	m.RemoveLock(l.PID)
	if _, err := m.ReadLock(); err == nil {
		t.Fatal("lock not removed")
	}
}

func TestStartLockIsExclusive(t *testing.T) {
	m := Manager{Home: t.TempDir()}
	release, ok := m.tryStartLock()
	if !ok {
		t.Fatal("first start lock refused")
	}
	if _, ok := m.tryStartLock(); ok {
		t.Fatal("second start lock granted while held")
	}
	release()
	if r, ok := m.tryStartLock(); !ok {
		t.Fatal("start lock not released")
	} else {
		r()
	}
}

func TestSpawnerFromEnv(t *testing.T) {
	t.Setenv("ONLYBASH_DAEMON_SPAWNER", "onlybash|42|/work/dir")
	sp := SpawnerFromEnv()
	if sp.Label != "onlybash" || sp.PID != 42 || !strings.HasSuffix(sp.Cwd, "dir") {
		t.Fatalf("spawner %+v", sp)
	}
}
