//go:build e2e && linux

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// openTyped opens a terminal in which the keys were pressed before the program
// started: the terminal still has the shell's modes, as in any start that takes
// a moment.
func (w *walk) openTyped(keys []string, args ...string) *terminal {
	w.t.Helper()
	w.panes++
	p := &terminal{walk: w, name: "early", sent: keys}
	begin := filepath.Join(w.dir, "begin")
	w.mustTmux(append([]string{"new-session", "-d", "-s", p.name, "-x", "100", "-y", "30", "-c", w.project,
		"sh", "-c", `echo waits; until [ -e "$0" ]; do sleep 0.05; done; "$@"; echo "[exit $?]"; exec sleep 1000`, begin, w.exe}, args...)...)
	p.wait("waits")
	p.mustTmux(append([]string{"send-keys", "-t", p.name}, keys...)...)
	p.wait(keys[0][max(0, len(keys[0])-10):]) // the terminal echoes it: it has them
	if err := os.WriteFile(begin, nil, 0o600); err != nil {
		w.t.Fatal(err)
	}
	return p
}

// What is typed while the program starts is in the prompt when it is there, and
// an Enter behind it sends it.
func TestTypedWhileItStarts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name       string
		keys, args []string
		want       []string
	}{
		{name: "sent", keys: []string{"hi there", "Enter"}, want: []string{"❯ hi there", "● ", ready}},
		{name: "a draft", keys: []string{"hi there"}, want: []string{"❯ hi there", ready}},
		{name: "a long draft", keys: []string{strings.Repeat("0123456789", 60) + "end"}, want: []string{"❯ 0123456789", "9end", ready}},
		{name: "two lines stay a draft", keys: []string{"hi there", "Enter", "and more", "Enter"}, want: []string{"❯ hi there and more", ready}},
		{name: "screen reader", keys: []string{"hi there", "Enter"}, args: []string{"--ax-screen-reader"}, want: []string{"you: hi there", "onlybash: "}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newWalk(t).openTyped(c.keys, c.args...)
			p.wait(c.want...)
		})
	}
}

// What is typed during the start answers no question: one that is open in the
// conversation, or the one about the folder.
func TestTypedWhileItStartsAnswersNothing(t *testing.T) {
	t.Parallel()
	for name, reader := range map[string][]string{"window": nil, "screen reader": {"--ax-screen-reader"}} {
		t.Run(name, func(t *testing.T) {
			w := newWalk(t)
			w.open(100, "--permission-mode", "manual", "run: touch made").wait("Do you want to proceed?")
			p := w.openTyped([]string{"y", "Enter"}, append(reader, "--permission-mode", "manual", "--continue")...)
			p.wait("touch made")
			time.Sleep(3 * time.Second)
			if _, err := os.Stat(filepath.Join(w.project, "made")); err == nil {
				p.fail("the command ran", p.screen())
			}
			t.Logf("\n%s", p.screen())
		})
	}
	t.Run("folder", func(t *testing.T) {
		w := newWalk(t)
		w.mkdir(filepath.Join(w.project, ".git"))
		p := w.openTyped([]string{"y", "Enter"})
		p.wait("Do you trust this folder?")
		time.Sleep(2 * time.Second)
		if s := p.screen(); !strings.Contains(s, "Do you trust this folder?") {
			p.fail("the question was answered", s)
		}
	})
}
