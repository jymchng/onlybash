//go:build !windows

package tui

import (
	"os"
	"strings"
	"testing"
)

// Bubble Tea reads 256 bytes at a time, and only when the terminal has some:
// nothing may stay behind in the reader. All of a long text comes, and its Enter.
func TestEarlyTextOfAnyLength(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		typed string
		enter bool
	}{
		{"hi\n", true},
		{"\n", false}, // nothing to send
		{strings.Repeat("x", 255) + "\n", true},
		{strings.Repeat("x", 256) + "\n", true},
		{strings.Repeat("x", 680) + "\n", true},
		{strings.Repeat("x", 256), false},
		{strings.Repeat("x", 680), false},
		{strings.Repeat("a line\n", 100), false},
		{"a line\n" + strings.Repeat("x", 680) + "\n", false},
	} {
		in, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.WriteString(c.typed); err != nil {
			t.Fatal(err)
		}
		r := newEscapeReader(in)
		r.begin()
		var got strings.Builder
		for p := make([]byte, 256); waitReadable(in.Fd(), 0); {
			n, err := r.Read(p)
			if err != nil {
				t.Fatal(err)
			}
			got.Write(p[:n])
		}
		if got.String() != c.typed || r.early.enter.Load() != c.enter {
			t.Errorf("%d characters typed: %d came, Enter %v, want %v", len(c.typed), got.Len(), r.early.enter.Load(), c.enter)
		}
		// What is typed later is not early any more.
		if _, err := w.WriteString("later\n"); err != nil {
			t.Fatal(err)
		}
		r.early.enter.Store(false)
		if n, err := r.Read(make([]byte, 256)); n != 6 || err != nil || r.early.enter.Load() {
			t.Errorf("%d characters typed: later %d, %v, Enter %v", len(c.typed), n, err, r.early.enter.Load())
		}
		_, _ = in.Close(), w.Close()
	}
}
