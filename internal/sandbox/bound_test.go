//go:build unix

package sandbox

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Programs of a plugin come last, so that they hide none of the system, also
// where the settings name another PATH.
func TestPathIsAppended(t *testing.T) {
	t.Parallel()
	first, last := t.TempDir(), t.TempDir()
	for dir, names := range map[string][]string{first: {"both"}, last: {"both", "mine"}} {
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\necho "+dir+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	base := first + ":" + os.Getenv("PATH")
	for name, l := range map[string]*Local{
		"the usual one": NewLocal(Policy{Workspace: t.TempDir()}),
		"the settings'": NewLocal(Policy{Workspace: t.TempDir(), Env: map[string]string{"PATH": base}}),
	} {
		res, err := l.Exec(context.Background(), ExecRequest{Command: `both 2>/dev/null; mine; echo "$PATH"`, Path: []string{last, "relative", "/a:b"}})
		if err != nil {
			t.Fatal(err)
		}
		want := last + "\n" + last + "\n" + os.Getenv("PATH") + ":" + last + "\n"
		if name != "the usual one" {
			want = first + "\n" + last + "\n" + base + ":" + last + "\n"
		}
		if res.Stdout != want {
			t.Errorf("%s:\n%s\nwant\n%s", name, res.Stdout, want)
		}
	}
}

const boundIn = "ONLYBASH_TEST_BOUND_IN"

// boundLines writes the ids of the command and of a child that it leaves
// behind, then goes on for long.
const boundLines = `sleep 300 & echo $! > child; echo $$ > main; read x && echo got input > input; exec sleep 300`

// TestBoundDaemon is no test: TestBoundCommandEndsWithItsDaemon runs it as the
// process that is killed.
func TestBoundDaemon(t *testing.T) {
	dir := os.Getenv(boundIn)
	if dir == "" {
		t.Skip("run by another test")
	}
	last := os.Getenv(boundIn+"_LAST") != ""
	_, _ = NewLocal(Policy{Workspace: dir}).Exec(context.Background(), ExecRequest{Command: boundLines, Bound: !last, NotAfterUs: last, Timeout: time.Minute, Output: io.Discard})
}

func await(t *testing.T, what string, there func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !there(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no %s", what)
		}
	}
}

func pidIn(t *testing.T, file string) (pid int) {
	t.Helper()
	await(t, "a process id in "+file, func() bool {
		data, _ := os.ReadFile(file)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		return pid > 0
	})
	return pid
}

func gone(t *testing.T, what string, pid int) {
	t.Helper()
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	await(t, "the end of "+what, func() bool { return !runs(pid) })
}

// runs does not count a process that has ended and that nobody has waited for.
func runs(pid int) bool {
	out, _ := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	stat := strings.TrimSpace(string(out))
	return stat != "" && !strings.HasPrefix(stat, "Z")
}

func TestBoundCommandEndsWithItsDaemon(t *testing.T) {
	t.Run("bound", func(t *testing.T) { endsWithItsDaemon(t) })
	t.Run("last", func(t *testing.T) { endsWithItsDaemon(t, boundIn+"_LAST=1") })
}

// Every command of the model: before, one went on after a daemon that was
// killed, and nobody could see or stop it.
func endsWithItsDaemon(t *testing.T, env ...string) {
	dir := t.TempDir()
	daemon := exec.Command(os.Args[0], "-test.run=^TestBoundDaemon$")
	daemon.Env = append(append(os.Environ(), boundIn+"="+dir), env...)
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	main, child := pidIn(t, filepath.Join(dir, "main")), pidIn(t, filepath.Join(dir, "child"))
	if !runs(main) || !runs(child) {
		t.Fatal("they do not run")
	}
	_ = daemon.Process.Kill() // no chance to tidy up
	_ = daemon.Wait()
	gone(t, "the command", main)
	gone(t, "its child", child)
	if _, err := os.Stat(filepath.Join(dir, "input")); err == nil {
		t.Error("the command read what is not for it")
	}
}

// One that ends by itself takes what it left behind with it, and its result
// is its own.
func TestBoundCommandEnds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	res, err := NewLocal(Policy{Workspace: dir}).Exec(context.Background(), ExecRequest{Command: "sleep 300 >/dev/null 2>&1 & echo $! > child; echo out; exit 3", Bound: true})
	if err != nil || res.ExitCode != 3 || res.Stdout != "out\n" || res.Stderr != "" || res.Duration > 20*time.Second {
		t.Fatalf("%+v %v", res, err)
	}
	gone(t, "its child", pidIn(t, filepath.Join(dir, "child")))

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	_ = os.Remove(filepath.Join(dir, "child"))
	go func() {
		defer close(done)
		_, _ = NewLocal(Policy{Workspace: dir}).Exec(ctx, ExecRequest{Command: boundLines, Bound: true, Timeout: time.Minute})
	}()
	main, child := pidIn(t, filepath.Join(dir, "main")), pidIn(t, filepath.Join(dir, "child"))
	stop()
	<-done
	gone(t, "the command", main)
	gone(t, "its child", child)
}

// Otherwise nothing changes for a command: what it leaves behind goes on, its
// wait ends, and it reads nothing.
func TestNotAfterUsChangesNothingElse(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	res, err := NewLocal(Policy{Workspace: dir}).Exec(context.Background(), ExecRequest{Command: "jobs; sleep 0.1 & wait; cat; sleep 300 >/dev/null 2>&1 & echo $! > child; echo out; exit 3", NotAfterUs: true, Timeout: 30 * time.Second})
	if err != nil || res.ExitCode != 3 || res.TimedOut || res.Stdout != "out\n" || res.Stderr != "" {
		t.Fatalf("%+v %v", res, err)
	}
	child := pidIn(t, filepath.Join(dir, "child"))
	defer func() { _ = syscall.Kill(child, syscall.SIGKILL) }()
	time.Sleep(300 * time.Millisecond)
	if !runs(child) {
		t.Error("what it left behind was killed")
	}
}
