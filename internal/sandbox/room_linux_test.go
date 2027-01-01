package sandbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestACommandWaitsForRoom(t *testing.T) {
	t.Parallel()
	used := 100
	r := &rooms{count: func() []room { return []room{{"processes and threads", "ulimit -u", used, 200, 8, 50}} }}
	now := time.Now()
	in := 0
	for ; r.enter(now) == nil; in++ {
		if in > 100 {
			t.Fatal("a burst is let in without an end")
		}
	}
	if in != 6 { // 100 + 6*8 is below 150
		t.Errorf("%d let in at once, want 6", in)
	}
	used = 180
	_, err := r.wait(t.Context(), 300*time.Millisecond)
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "180 of the 200 processes and threads") || !strings.Contains(err.Error(), "ulimit -u") {
		t.Errorf("full: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.wait(ctx, time.Minute); !errors.Is(err, context.Canceled) {
		t.Errorf("a turn that is stopped: %v", err)
	}
	used = 10
	leave, err := r.wait(t.Context(), 5*time.Second)
	if err != nil {
		t.Fatalf("room again: %v", err)
	}
	// Few commands run: they are not what takes the room.
	used = 199
	leave()
	for r.runs >= roomForSome {
		r.leave()
	}
	if _, err := r.wait(t.Context(), 0); err != nil {
		t.Errorf("few run: %v", err)
	}
}

// A command that is let in can start programs of its own: one that is not let
// start any says "Cannot fork" and has done half of its work, or none (card #541).
func TestACommandThatIsLetInCanStartPrograms(t *testing.T) {
	t.Parallel()
	for _, n := range []int{200, 1000, 1500, 4096, processesPlenty - 1} {
		used := 0
		for !(room{used: used, limit: n, each: processesEach, free: processesFree(n)}).full(0) {
			used++
		}
		if most := commandProcesses(n); used-1+processesEach > most {
			t.Errorf("limit %d: let in with %d in use, and may have %d", n, used-1, most)
		}
	}
}

func TestTheTightestGroupCounts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put := func(name, text string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("self", "1:name=systemd:/x\n0::/a/b\n")
	put("fs/a/b/pids.max", "max\n")
	put("fs/a/b/pids.current", "7\n")
	put("fs/a/pids.max", "1000\n")
	put("fs/a/pids.current", "900\n")
	if used, limit, ok := groupProcesses(filepath.Join(dir, "self"), filepath.Join(dir, "fs")); used != 900 || limit != 1000 || !ok {
		t.Errorf("%d of %d, %v", used, limit, ok)
	}
	put("fs/a/pids.max", "max\n")
	if _, _, ok := groupProcesses(filepath.Join(dir, "self"), filepath.Join(dir, "fs")); ok {
		t.Error("a limit where there is none")
	}
}

func TestOnlyAStartThatFailedIsTriedAgain(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]bool{
		&os.PathError{Op: "fork/exec", Path: "/bin/sh", Err: syscall.EAGAIN}: true,
		os.NewSyscallError("pipe2", syscall.EMFILE):                          true,
		&os.PathError{Op: "fork/exec", Path: "/bin/sh", Err: syscall.ENOENT}: false,
		context.DeadlineExceeded:                                             false,
	} {
		if noRoom(err) != want {
			t.Errorf("%v: %v", err, !want)
		}
	}
}

// A command that ended well is no failure when something it left behind keeps its
// output open: the model would run it again.
func TestACommandThatLeavesSomethingBehindHasRun(t *testing.T) {
	t.Parallel()
	l := NewLocal(Policy{Workspace: t.TempDir()})
	defer l.Close()
	res, err := l.Exec(t.Context(), ExecRequest{Command: "echo done; sleep 5 &"})
	if err != nil || res.ExitCode != 0 || !strings.Contains(res.Stdout, "done") {
		t.Fatalf("%+v %v", res, err)
	}
}
