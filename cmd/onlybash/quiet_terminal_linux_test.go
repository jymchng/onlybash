package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
)

// Card #488: a program that only starts asks the terminal nothing. Bubble Tea
// asks for the background colour in its init, and a terminal that never answers
// held up `onlybash version` for five seconds.
func TestStartAsksTheTerminalNothing(t *testing.T) {
	if term := os.Getenv("ONLYBASH_TEST_TERM"); term != "" {
		if os.Getenv("TERM") != term {
			t.Errorf("TERM is %q now", os.Getenv("TERM"))
		}
		return
	}
	person, tty := pseudoTerminal(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestStartAsksTheTerminalNothing$", "-test.v")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "ONLYBASH_TEST_TERM=xterm-256color", "CI=", "COLORFGBG=")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() {
		ended <- cmd.Wait()
		fmt.Fprintln(tty, "ENDED")
	}()
	var seen []byte
	buf := make([]byte, 4096)
	for !bytes.Contains(seen, []byte("ENDED")) {
		n, err := person.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		seen = append(seen, buf[:n]...)
	}
	if err := <-ended; err != nil {
		t.Errorf("%v: %q", err, seen)
	}
	if bytes.Contains(seen, []byte("\x1b]11;?")) || bytes.Contains(seen, []byte("\x1b[6n")) {
		t.Errorf("the terminal is asked: %q", seen)
	}
}
