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
