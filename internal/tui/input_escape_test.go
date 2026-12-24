package tui

import (
	"bytes"
	"io"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/steadytest"
)

// readAll reads from r until it has n bytes or the deadline passes.
func readAllN(t *testing.T, r io.Reader, n int, timeout time.Duration) []byte {
	t.Helper()
	done := make(chan []byte, 1)
	go func() {
		var out []byte
		buf := make([]byte, n)
		for len(out) < n {
			k, err := r.Read(buf[:n-len(out)])
			out = append(out, buf[:k]...)
			if err != nil {
				break
			}
		}
		done <- out
	}()
	select {
	case b := <-done:
		return b
	case <-time.After(timeout):
		t.Fatalf("read timed out after %d bytes", n)
		return nil
	}
}

// A mouse sequence split across two writes arrives as one complete escape
// sequence, never leaking its tail into the input.
func TestEscapeReaderReassemblesSplitSGR(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("waitReadable does not wait there: the console sends whole events")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	er := newEscapeReader(r)

	go func() {
		w.Write([]byte("\x1b[<65;9;"))
		time.Sleep(10 * time.Millisecond)
		w.Write([]byte("19M"))
	}()
	buf := make([]byte, 64)
	n, err := er.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(buf[:n]); got != "\x1b[<65;9;19M" {
		t.Fatalf("read %q, want the whole sequence", got)
	}
}

// A lone ESC (the Esc key) is delivered after the short wait, not stuck.
func TestEscapeReaderDeliversLoneEsc(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	er := newEscapeReader(r)
	steadytest.Within(t, "a lone ESC", time.Second, func() {
		go w.Write([]byte{0x1b})
		buf := make([]byte, 8)
		n, err := er.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		if n != 1 || buf[0] != 0x1b {
			t.Fatalf("read %q, want lone ESC", buf[:n])
		}
	})
}

// A read is never cut in the middle of an escape sequence at the caller's
// buffer size.
func TestEscapeReaderNeverCutsSequence(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	er := newEscapeReader(r)
	// Two sequences back to back; a buffer that holds one but not both must
	// return the first whole — never a prefix that splits the second.
	go w.Write([]byte("\x1b[<64;1;1M\x1b[<65;2;2M"))
	buf := make([]byte, 16)
	n, err := er.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(buf[:n]); got != "\x1b[<64;1;1M" {
		t.Fatalf("cut mid-sequence: read %q", got)
	}
}

func TestSafeCut(t *testing.T) {
	cases := []struct {
		in    string
		limit int
		want  string
	}{
		{"abcdef", 4, "abcd"},
		{"ab\x1b[<65;1;1M", 5, "ab"}, // would cut the sequence: stop before ESC
		{"ab\x1b[<65;1;1M", 12, "ab\x1b[<65;1;1M"},
		{"\x1b[<65;1;1M", 4, ""}, // only the sequence fits: hand it over whole next read
		{"a\x1bb", 5, "a\x1bb"},  // Alt+b is complete
	}
	for _, tc := range cases {
		if got := string([]byte(tc.in)[:safeCut([]byte(tc.in), tc.limit)]); got != tc.want {
			t.Errorf("safeCut(%q,%d) = %q, want %q", tc.in, tc.limit, got, tc.want)
		}
	}
}

func TestCompleteEscape(t *testing.T) {
	for _, s := range []string{"\x1b[<65;1;1M", "\x1b[A", "\x1bOA", "\x1b[M abc", "\x1b]0;title\x07", "\x1ba"} {
		if !completeEscape([]byte(s)) {
			t.Errorf("completeEscape(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"\x1b", "\x1b[", "\x1b[<65;1;1", "\x1bO", "\x1b]0;title"} {
		if completeEscape([]byte(s)) {
			t.Errorf("completeEscape(%q) = true, want false", s)
		}
	}
}

var _ = bytes.Equal

// A zero-length read never consumes input and never returns data.
func TestEscapeReaderZeroLengthRead(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	er := newEscapeReader(r)
	go w.Write([]byte("abc"))
	n, err := er.Read(nil)
	if n != 0 || err != nil {
		t.Fatalf("Read(nil) = %d, %v; want 0, nil", n, err)
	}
	buf := make([]byte, 8)
	n, _ = er.Read(buf)
	if string(buf[:n]) != "abc" {
		t.Fatalf("input lost after zero-length read: %q", buf[:n])
	}
}

// An ESC byte inside an OSC body does not end the sequence early.
func TestCompleteEscapeOSCWithEmbeddedESC(t *testing.T) {
	if completeEscape([]byte("\x1b]0;ab\x1bd")) {
		t.Fatal("split OSC with an ESC inside the body treated as complete")
	}
	if !completeEscape([]byte("\x1b]0;ab\x1bd\x07")) {
		t.Fatal("terminated OSC not recognised")
	}
	if !completeEscape([]byte("\x1b]0;ab\x1bd\x1b\\")) {
		t.Fatal("ST-terminated OSC not recognised")
	}
}

func TestIncompleteEscapeTail(t *testing.T) {
	cases := []struct {
		in   string
		wait time.Duration
		inc  bool
	}{
		{"abc", 0, false},
		{"\x1b[<65;1;1M", 0, false},
		{"abc\x1b", loneEscWait, true},
		{"abc\x1b[<65;1", partialSeqWait, true},
		{"\x1b]0;title", partialSeqWait, true},
		{"\x1b]0;title\x07", 0, false},
		{"\x1b]0;ab\x1bd", partialSeqWait, true}, // ESC inside OSC body: still incomplete
	}
	for _, tc := range cases {
		w, inc := incompleteEscapeTail([]byte(tc.in))
		if w != tc.wait || inc != tc.inc {
			t.Errorf("incompleteEscapeTail(%q) = (%v,%v), want (%v,%v)", tc.in, w, inc, tc.wait, tc.inc)
		}
	}
}

// escapeLen/safeCut return and respect the full OSC length, ST terminator
// included (not cutting before it).
func TestEscapeLenOSC(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"\x1b]0;t\x1b\\", 7},
		{"\x1b]0;t\x07", 6},
		{"\x1b[<65;12;20M", 12},
		{"\x1b[A", 3},
		{"\x1bOA", 3},
	}
	for _, tc := range cases {
		if l, ok := escapeLen([]byte(tc.in)); !ok || l != tc.want {
			t.Errorf("escapeLen(%q) = (%d,%v), want (%d,true)", tc.in, l, ok, tc.want)
		}
	}
	// An ST-terminated OSC (7 bytes) does not fit a 5-byte limit: cut before
	// it (0), never before the ST terminator; it fits at its full length.
	if got := safeCut([]byte("\x1b]0;t\x1b\\"), 5); got != 0 {
		t.Errorf("safeCut OSC ST limit 5 = %d, want 0", got)
	}
	if got := safeCut([]byte("\x1b]0;t\x1b\\"), 7); got != 7 {
		t.Errorf("safeCut OSC ST limit 7 = %d, want 7", got)
	}
	// incompleteEscapeTail on a complete ST OSC: nothing left to wait for.
	if w, inc := incompleteEscapeTail([]byte("\x1b]0;t\x1b\\")); inc || w != 0 {
		t.Errorf("incompleteEscapeTail ST OSC = (%v,%v), want (0,false)", w, inc)
	}
}

// A focus report split across reads is handed over whole (PRD-072, S72-6), so
// its tail is never typed into the composer.
func TestEscapeReaderFocusReports(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("waitReadable does not wait there: the console sends whole events")
	}
	for _, report := range []string{"\x1b[I", "\x1b[O"} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		er := newEscapeReader(r)
		go func() {
			_, _ = w.Write([]byte(report[:2]))
			time.Sleep(10 * time.Millisecond)
			_, _ = w.Write([]byte(report[2:]))
		}()
		buf := make([]byte, 8)
		n, err := er.Read(buf)
		if err != nil || string(buf[:n]) != report {
			t.Errorf("read %q, %v; want %q", buf[:n], err, report)
		}
		r.Close()
		w.Close()
	}
}
