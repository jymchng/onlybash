package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// A resumed conversation was drawn 80 columns wide whatever the terminal, so
// its text moved when earlier messages loaded.
func TestResumeDrawsAtTheTerminalsWidth(t *testing.T) {
	person, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no pseudo-terminal:", err)
	}
	defer person.Close()
	fd := int(person.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	tty, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	for _, width := range []uint16{60, 140} {
		if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 30, Col: width}); err != nil {
			t.Fatal(err)
		}
		entries := []map[string]any{{"role": "assistant", "content": strings.Repeat("word ", 100)}}
		m := newModel(Options{Out: tty, History: entries})
		longest := 0
		for _, l := range strings.Split(stripANSI(layoutText(strings.Join(m.history[1:], ""), m.contentWidth())), "\n") {
			longest = max(longest, len(strings.TrimSpace(l)))
		}
		if longest > int(width) || longest < int(width)-12 {
			t.Errorf("%d columns: the longest line has %d", width, longest)
		}
	}
}
