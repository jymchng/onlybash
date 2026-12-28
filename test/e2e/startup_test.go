//go:build e2e && linux

package e2e

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestStartupCeiling catches a start that waits for something: a time-out, the
// network, a lock. The ceilings are some ten times what a busy machine takes, and
// the fastest of five runs counts, so load does not fail it. Work that only grows
// is caught by counting it: TestStartupInitWork.
func TestStartupCeiling(t *testing.T) {
	w := newWalk(t)
	for _, c := range []struct {
		name    string
		ceiling time.Duration
		want    string
		args    []string
	}{
		{"version", 2 * time.Second, "onlybash", []string{"version"}},
		{"-p with a stand-in model", 6 * time.Second, "hi", []string{"-p", "hi"}},
	} {
		best := time.Hour
		for range 5 {
			cmd := exec.Command(w.exe, c.args...)
			cmd.Env, cmd.Dir = w.env, w.project
			start := time.Now()
			out, err := cmd.CombinedOutput()
			best = min(best, time.Since(start))
			if err != nil || !strings.Contains(string(out), c.want) {
				t.Fatalf("%s: %v\n%s", c.name, err, out)
			}
		}
		t.Logf("%s: %v", c.name, best.Round(time.Millisecond))
		if best > c.ceiling {
			t.Errorf("%s took %v at best, ceiling %v: what does it wait for?", c.name, best, c.ceiling)
		}
	}
}

// TestTerminalStartCeiling is the same for the terminal, from the call to the
// first key that it takes, with a daemon to start and with one that runs.
func TestTerminalStartCeiling(t *testing.T) {
	w := newWalk(t)
	const ceiling = 6 * time.Second
	for _, running := range []bool{false, true} {
		best := time.Hour
		for range 5 {
			if !running {
				w.command("stop")
			}
			start := time.Now()
			p := w.open(100)
			p.wait(ready)
			p.keys("Z")
			p.wait("❯ Z")
			best = min(best, time.Since(start))
			p.keys("C-c")
			p.waitGone("❯ Z")
			p.say("/exit ")
			p.wait("[exit 0]")
		}
		t.Logf("daemon running %v: %v", running, best.Round(time.Millisecond))
		if best > ceiling {
			t.Errorf("daemon running %v: %v at best, ceiling %v: what does it wait for?", running, best, ceiling)
		}
	}
}

// command runs the program without a terminal.
func (w *walk) command(args ...string) {
	w.t.Helper()
	cmd := exec.Command(w.exe, args...)
	cmd.Env, cmd.Dir = w.env, w.project
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("onlybash %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// Screen reader mode in the real program: lines with labels, no full-screen
// view, no boxes.
func TestTerminalScreenReader(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	p := w.open(100, "--ax-screen-reader")
	p.wait("[Screen Reader Mode: on via flag]")
	p.keys("Space", "BSpace") // any key ends the quiet time
	p.keys("h", "i", "Enter")
	p.wait("you: hi", "onlybash: ")
	if s := p.settled(); strings.ContainsAny(s, "│─╭╰▔❯●⎿") {
		p.fail("signs that mean nothing when read out", s)
	}
	p.keys("/", "e", "x", "i", "t", "Space", "Enter")
	p.wait("[exit 0]")
	if s := p.screen(); !strings.Contains(s, "you: hi") {
		p.fail("the conversation did not stay on the screen", s)
	}
}
