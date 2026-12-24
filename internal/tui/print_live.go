package tui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/core"
)

// liveRedrawEvery is how often a line that a command redraws in place (a
// progress bar) is printed again; its last state is always printed.
const liveRedrawEvery = 5 * time.Second

// liveTailMax is the most lines one tool.output event carries.
const liveTailMax = 8

// LiveOutput prints the new output lines of running commands for the text
// output of `run --verbose` and `-p --verbose` (PRD-048). Each tool.output
// event carries only the newest lines, so a line is printed when it was not
// in the call's previous event.
type LiveOutput struct {
	w     io.Writer
	now   func() time.Time
	calls map[string]*liveCall
}

type liveCall struct {
	tail    []string
	total   float64
	printed string    // the last line as printed
	at      time.Time // when it was printed
}

// NewLiveOutput returns a LiveOutput writing to w; nil is os.Stderr.
func NewLiveOutput(w io.Writer) *LiveOutput {
	if w == nil {
		w = os.Stderr
	}
	return &LiveOutput{w: w, now: time.Now, calls: map[string]*liveCall{}}
}

// See prints what ev adds. A nil LiveOutput prints nothing.
func (l *LiveOutput) See(ev *core.Event) {
	if l == nil {
		return
	}
	id, _ := ev.Data["tool_call_id"].(string)
	c := l.calls[id]
	switch ev.Type {
	case "tool.end":
		if c != nil {
			l.printLast(c, c.tail[len(c.tail)-1])
			delete(l.calls, id)
		}
	case "tool.output":
		text, _ := ev.Data["tail"].(string)
		total, _ := ev.Data["total_bytes"].(float64)
		if strings.TrimSpace(text) == "" || c != nil && total <= c.total {
			return // nothing visible, or replayed after a reconnect
		}
		tail := strings.Split(text, "\n")
		for i := range tail {
			tail[i] = plainLine(tail[i])
		}
		if c == nil {
			c = &liveCall{}
			l.calls[id] = c
			if len(tail) >= liveTailMax && total > float64(len(text)+2) {
				fmt.Fprintln(l.w, "  ⎿ …") // printed more than the event carries
			}
		}
		seen := tailOverlap(c.tail, tail)
		switch {
		case seen == 0 && c.tail != nil:
			l.printLast(c, c.tail[len(c.tail)-1])
			fmt.Fprintln(l.w, "  ⎿ …") // lines went by between two events
		case seen > 0 && (seen < len(tail) || l.now().Sub(c.at) >= liveRedrawEvery):
			l.printLast(c, tail[seen-1])
		}
		for _, line := range tail[seen:] {
			l.print(c, line)
		}
		c.tail, c.total = tail, total
	}
}

// printLast prints the current state of the line printed last, if it changed.
//
//go:noinline
func (l *LiveOutput) printLast(c *liveCall, line string) {
	if line != c.printed {
		l.print(c, line)
	}
}

func (l *LiveOutput) print(c *liveCall, line string) {
	fmt.Fprintln(l.w, "  ⎿ "+line)
	c.printed, c.at = line, l.now()
}

// tailOverlap is how many leading lines of next were already in prev. prev's
// last line may since have grown or been redrawn, and next's first line may
// have lost its beginning.
func tailOverlap(prev, next []string) int {
	same := func(a, b []string) bool {
		for i := range a {
			if a[i] != b[i] && (i > 0 || !strings.HasSuffix(a[i], b[i])) {
				return false
			}
		}
		return true
	}
	for n := min(len(prev), len(next)); n > 0; n-- {
		if same(prev[len(prev)-n:], next[:n]) {
			return n
		}
	}
	for n := min(len(prev), len(next)); n > 0; n-- {
		// One line alone is no evidence, unless it is all there is.
		if (n > 1 || len(prev) == 1 || len(next) == 1) && same(prev[len(prev)-n:len(prev)-1], next[:n-1]) {
			return n
		}
	}
	return 0
}

// plainLine drops what could drive the terminal from a line of output.
func plainLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return -1
		}
		return r
	}, stripANSI(s))
}
