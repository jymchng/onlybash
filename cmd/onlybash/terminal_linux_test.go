package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// screen is what a person has seen so far.
type screen struct {
	mu   sync.Mutex
	seen []byte
}

func watch(t *testing.T, person *os.File) *screen {
	t.Helper()
	s := &screen{}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := person.Read(buf)
			s.mu.Lock()
			s.seen = append(s.seen, buf[:n]...)
			s.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return s
}

func (s *screen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.seen)
}

func (s *screen) has(text string) bool { return strings.Contains(s.text(), text) }

func (s *screen) wait(text string) bool {
	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(5 * time.Millisecond) {
		if s.has(text) {
			return true
		}
	}
	return false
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
			screen := watch(t, person)
			go func() {
				screen.wait("[y/n]")
				_, _ = person.WriteString("n\n")
			}()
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
			if !screen.wait("END") || !screen.has("Do you trust this ") {
				t.Errorf("no question on the terminal: %q", screen.text())
			}
		})
	}
}
