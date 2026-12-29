package sandbox

import (
	"bufio"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// again runs this test as another program, with a part of its own.
func again(test, part string) *exec.Cmd {
	c := exec.Command(os.Args[0], "-test.run=^"+test+"$")
	c.Env = append(os.Environ(), "OB_TEST_PART="+part)
	return c
}

// told reads "NAME PID" from what a part prints.
func told(t *testing.T, r *bufio.Reader, name string) windows.Handle {
	t.Helper()
	for {
		line, err := r.ReadString('\n')
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), name+" "); ok {
			pid, _ := strconv.Atoi(rest)
			h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
			if err != nil {
				t.Fatalf("%s %d: %v", name, pid, err)
			}
			t.Cleanup(func() { _ = windows.CloseHandle(h) })
			return h
		}
		if err != nil {
			t.Fatalf("%s never came: %v", name, err)
		}
	}
}

func ended(h windows.Handle, within time.Duration) bool {
	ev, err := windows.WaitForSingleObject(h, uint32(within.Milliseconds()))
	return err == nil && ev == windows.WAIT_OBJECT_0
}

// What a command started ends with the command, and with a daemon that is
// killed, also when the program in between is gone, as in Git Bash. What a
// command left behind goes on.
func TestStartedProgramsEndWithUs(t *testing.T) {
	const name = "TestStartedProgramsEndWithUs"
	part := os.Getenv("OB_TEST_PART")
	start := func(c *exec.Cmd) {
		c.Stdout = os.Stdout
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
	}
	switch part {
	case "daemon", "daemon-kills", "daemon-over":
		c := again(name, "command")
		c.Stdout = os.Stdout
		over, err := Start(c)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.Wait() // the command ends, and leaves one behind
		if part == "daemon-over" {
			over()
		}
		_, _ = os.Stdin.Read(make([]byte, 1))
		if part == "daemon-kills" {
			_ = killProcessGroup(c.Process.Pid)
		}
		_, _ = os.Stdin.Read(make([]byte, 1))
		return
	case "command":
		start(again(name, "left"))
		return
	case "left":
		_, _ = os.Stdout.WriteString("LEFT " + strconv.Itoa(os.Getpid()) + "\n")
		time.Sleep(20 * time.Second)
		return
	}
	for _, c := range []struct {
		part  string
		kill  bool
		wait  time.Duration
		ended bool
	}{{"daemon", true, 5 * time.Second, true}, {"daemon-kills", false, 5 * time.Second, true}, {"daemon-over", true, time.Second, false}} {
		d := again(name, c.part)
		in, err := d.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		r, err := d.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Start(); err != nil {
			t.Fatal(err)
		}
		left := told(t, bufio.NewReader(r), "LEFT")
		time.Sleep(300 * time.Millisecond) // its parent ends
		if c.kill {
			_ = d.Process.Kill()
		} else {
			_, _ = in.Write([]byte("x"))
		}
		if got := ended(left, c.wait); got != c.ended {
			t.Errorf("%s: ended %v, want %v", c.part, got, c.ended)
		}
		_ = d.Process.Kill()
		_ = d.Wait()
	}
}
