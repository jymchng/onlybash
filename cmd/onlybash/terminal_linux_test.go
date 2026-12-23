package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jymchng/onlybash/internal/termtext"
)

// pseudoTerminal is a terminal and the side a person sees and types on.
func pseudoTerminal(t *testing.T) (person, tty *os.File) {
	t.Helper()
	person, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no pseudo-terminal:", err)
	}
	t.Cleanup(func() { person.Close() })
	if err := unix.IoctlSetPointerInt(int(person.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(person.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	tty, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tty.Close() })
	return person, tty
}

// The program hands its commands a wrapped terminal (main.go). The question
// about an untrusted repository must appear on it, and a no must stop.
func TestAskOnWrappedTerminal(t *testing.T) {
	for name, args := range map[string][]string{"client": nil, "background": {"--bg", "hi"}} {
		t.Run(name, func(t *testing.T) {
			project := unpacked(t)
			if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
			person, tty := pseudoTerminal(t)
			stdin := os.Stdin
			os.Stdin = tty
			t.Cleanup(func() { os.Stdin = stdin })
			if _, err := person.WriteString("n\n"); err != nil {
				t.Fatal(err)
			}
			out := termtext.Terminal(tty)
			if _, wrapped := out.(*termtext.Writer); !wrapped {
				t.Fatal("the terminal is not wrapped")
			}
			ok, done := askBeforeStart(args, out, out)
			done()
			if ok {
				t.Error("started in an untrusted repository after a no")
			}
			fmt.Fprintln(tty, "END")
			var seen []byte
			buf := make([]byte, 4096)
			for start := time.Now(); !bytes.Contains(seen, []byte("END")) && time.Since(start) < 10*time.Second; {
				n, err := person.Read(buf)
				if err != nil {
					break
				}
				seen = append(seen, buf[:n]...)
			}
			if !bytes.Contains(seen, []byte("Do you trust this ")) {
				t.Errorf("no question on the terminal: %q", seen)
			}
		})
	}
}
