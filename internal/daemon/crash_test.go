package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain is also the daemon these tests start (see fakeDaemon).
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "server" {
		fakeDaemon()
	}
	os.Exit(m.Run())
}

func fakeDaemon() {
	if why := os.Getenv("OB_TEST_NO_START"); why != "" {
		fmt.Println("onlybash server: " + why)
		os.Exit(1)
	}
	m := Manager{Home: os.Getenv("ONLYBASH_HOME")}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	if err := m.WriteLock(Lock{PID: os.Getpid(), URL: "http://" + ln.Addr().String(), StartedAt: time.Now()}); err != nil {
		fmt.Println("onlybash server: " + err.Error()) // as the real one does
		os.Exit(1)
	}
	go func() {
		time.Sleep(time.Minute)
		os.Exit(0)
	}()
	_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/die" {
			panicNow := func() { panic("my prompt sk-fake") }
			go panicNow()
			select {}
		}
		_, _ = w.Write([]byte("{}"))
	}))
}

func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

func TestDaemonThatCannotStartSaysWhyAtOnce(t *testing.T) {
	t.Setenv("OB_TEST_NO_START", "no room for the port")
	m := Manager{Home: t.TempDir()}
	start := time.Now()
	_, _, err := m.Connect(context.Background(), "test")
	if err == nil || !strings.Contains(err.Error(), "did not start: no room for the port. Log: "+m.LogPath()) {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 15*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestCrashIsRecordedAndTheNextDaemonStarts(t *testing.T) {
	var told []string
	m := Manager{Home: t.TempDir(), Notice: func(s string) { told = append(told, s) }}
	ctx := context.Background()
	t.Cleanup(func() {
		if t.Failed() {
			for _, p := range []string{m.LogPath(), m.StderrPath(), m.LockPath()} {
				b, err := os.ReadFile(p)
				t.Logf("%s: %v\n%s", filepath.Base(p), err, b)
			}
		}
		_, _ = m.Stop(context.Background())
	})
	_, first, err := m.Connect(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	if e := m.LastEnding(); e != nil || len(told) > 0 {
		t.Fatalf("an ending before any: %+v %q", e, told)
	}
	_, _ = http.Get(first.URL + "/die")
	for i := 0; alive(first.PID) && i < 100; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	c, err := m.Recover(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL() == first.URL {
		t.Fatal("still the dead daemon")
	}
	e := m.LastEnding()
	if e == nil || e.PID != first.PID || len(told) != 1 || !strings.Contains(told[0], "crashed. Log: "+e.Log) {
		t.Fatalf("%+v, told %q", e, told)
	}
	b, err := os.ReadFile(e.Log)
	if err != nil || filepath.Dir(e.Log) != m.CrashDir() || strings.Contains(string(b), "sk-fake") || !strings.Contains(string(b), "crash_test.go:") {
		t.Fatalf("%v in %s:\n%s", err, e.Log, b)
	}
	if raw, _ := os.ReadFile(m.StderrPath()); len(raw) > 0 {
		t.Fatalf("private text left behind: %s", raw)
	}

	// A daemon that somebody stopped stays stopped.
	if _, err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Recover(ctx, "test"); !errors.Is(err, ErrStopped) {
		t.Fatal(err)
	}
}

// The next daemon writes its lock over that of the one that crashed, while
// whoever starts it reads the file again and again. An error would say that no
// daemon runs.
func TestLockIsReplacedWhileItIsRead(t *testing.T) {
	m := Manager{Home: t.TempDir()}
	if err := m.WriteLock(Lock{PID: 1}); err != nil {
		t.Fatal(err)
	}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				if _, err := m.ReadLock(); err != nil {
					t.Errorf("read: %v", err)
				}
				time.Sleep(100 * time.Microsecond)
			}
		}
	}()
	for i := 2; i < 200; i++ {
		if err := m.WriteLock(Lock{PID: i}); err != nil {
			t.Errorf("lock %d: %v", i, err)
			break
		}
	}
	close(stop)
	<-stopped
	if l, err := m.ReadLock(); err != nil || l.PID != 199 && !t.Failed() {
		t.Errorf("%+v %v", l, err)
	}
}

func TestKilledDaemonIsRecordedOnce(t *testing.T) {
	m := Manager{Home: t.TempDir()}
	pid := deadPID(t)
	if err := m.WriteLock(Lock{PID: pid, Version: "v1", StartedAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	e := m.LastEnding()
	if e == nil || e.Reason != "" || e.Log != m.LogPath() || !strings.Contains(e.String(), "it was killed") {
		t.Fatalf("%+v", e)
	}
	m.EndingTold(*e)
	if _, err := m.Stop(context.Background()); err != nil { // removes the lock
		t.Fatal(err)
	}
	var kept Ending
	b, _ := os.ReadFile(m.endingPath())
	if err := json.Unmarshal(b, &kept); err != nil || !kept.Told || kept.PID != pid {
		t.Fatalf("%v %s", err, b)
	}
}

func TestStartLockOfADeadProgramIsTaken(t *testing.T) {
	m := Manager{Home: t.TempDir()}
	_ = os.MkdirAll(m.dir(), 0o700)
	if err := os.WriteFile(m.startLockPath(), []byte(fmt.Sprintln(deadPID(t))), 0o600); err != nil {
		t.Fatal(err)
	}
	release, ok := m.tryStartLock()
	if !ok {
		t.Fatal("still held")
	}
	release()
}
