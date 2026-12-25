package engine

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "confined" {
		confined(os.Args[2])
	}
	os.Exit(m.Run())
}

// confined is a process without rights that tries what a script could do
// through a hole in the engine.
func confined(file string) {
	if err := confine(); err != nil {
		fmt.Println("missing:", err)
		os.Exit(3)
	}
	refused := func(what string, err error) {
		if !errors.Is(err, syscall.EPERM) && !errors.Is(err, syscall.EACCES) {
			fmt.Println(what+":", err)
		}
	}
	try := func() {
		_, err := os.ReadFile(file)
		refused("read a file", err)
		refused("write a file", os.WriteFile(file, nil, 0o600))
		refused("delete a file", os.Remove(file))
		_, err = os.ReadDir("/")
		refused("list a folder", err)
		_, err = os.Stat(file)
		refused("look at a file", err)
		refused("start a program", syscall.Exec("/bin/true", nil, nil))
		_, err = syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
		refused("a socket", err)
		refused("a signal to another", syscall.Kill(os.Getppid(), 0))
		refused("a signal to a thread of another", unix.Tgkill(os.Getppid(), os.Getppid(), 0))
		refused("watch another", unix.PtraceAttach(os.Getppid()))
		_, _, e := syscall.RawSyscall(syscall.SYS_CLONE, uintptr(syscall.SIGCHLD), 0, 0)
		refused("another process", e)
	}
	try()
	// All threads, old and new, and Go still works.
	done := make(chan bool)
	for range 8 {
		go func() { runtime.LockOSThread(); try(); time.Sleep(10 * time.Millisecond); done <- true }()
	}
	for range 8 {
		<-done
	}
	for range 5 {
		_ = make([]byte, 50<<20)
		runtime.GC()
	}
	fmt.Println("done", time.Now().Location() != nil)
	os.Exit(0)
}

func TestTheEngineGivesUpItsRights(t *testing.T) {
	file := t.TempDir() + "/file"
	if err := os.WriteFile(file, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(os.Args[0], "confined", file).CombinedOutput()
	if strings.HasPrefix(string(out), "missing:") {
		t.Skipf("this kernel cannot: %s", out)
	}
	if err != nil || string(out) != "done true\n" {
		t.Errorf("%v\n%s", err, out)
	}
	if b, err := os.ReadFile(file); string(b) != "mine" {
		t.Error("the file was changed", err)
	}
}
