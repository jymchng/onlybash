package tui

// Terminal escape sequences (mouse reports, focus events, bracketed-paste
// markers) arrive from the terminal as one write, but the reading side can see
// them split across reads: a burst of mouse-wheel reports over ssh or a slow
// pty, or bubbletea's 256-byte input buffer boundary. bubbletea parses each
// read as whole events, so a split mouse report leaks its tail ("[<65;12;20M")
// into the composer as typed text. escapeReader hands bubbletea only whole
// sequences: it waits (briefly) for the rest of an ESC-started sequence at the
// end of the buffer, and never cuts a read in the middle of one.

import (
	"bytes"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// How long to hold an incomplete escape sequence before letting it through.
// A trailing lone ESC could be the Esc key, so it waits only briefly; a
// partial CSI/SS3 (ESC [ / ESC O) is almost certainly a split sequence, so it
// waits long enough for a slow link to deliver the rest.
var (
	loneEscWait    = 30 * time.Millisecond
	partialSeqWait = 250 * time.Millisecond
)

// escapeReader wraps a TTY file so every Read ends on a complete escape
// sequence. It implements term.File (Fd, Name, Write, Close), so bubbletea
// still puts the terminal into raw mode on the wrapped descriptor.
type escapeReader struct {
	f       *os.File
	pending []byte
	// background takes the terminal's answers about its background, which are
	// no keys. nil: they are dropped.
	background chan bool
	// status takes that the terminal knows OSC 7501 (program_status.go).
	status chan bool
	// pasting: what was read last ended in a paste (plainKeys).
	pasting bool
	long    *longPastes
	early   earlyKeys // what was typed before the program (typed_early.go)
}

func newEscapeReader(f *os.File) *escapeReader { return &escapeReader{f: f, long: new(longPastes)} }

func (r *escapeReader) Fd() uintptr                 { return r.f.Fd() }
func (r *escapeReader) Name() string                { return r.f.Name() }
func (r *escapeReader) Write(p []byte) (int, error) { return r.f.Write(p) }
func (r *escapeReader) Close() error                { return r.f.Close() }

func (r *escapeReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil // never consume input for a zero-length read
	}
	if len(r.pending) == 0 {
		// Less than p holds: Bubble Tea waits for more when p is full, and what
		// does not fit into p is not asked for before the next key.
		buf := make([]byte, max(64, len(p)-96))
		n, err := r.f.Read(buf)
		if n > 0 {
			r.pending = append(r.pending, buf[:n]...)
			r.finishTail(n + 48)
			r.takeEarly(n == len(buf))
			r.takeAnswers("\x1b]11;", r.background, backgroundReply)
			r.takeAnswers(statusPrefix, r.status, statusReply)
			r.pending = r.long.keep(plainKeys(r.pending, &r.pasting))
		} else if err != nil {
			return 0, err
		}
	}
	cut := safeCut(r.pending, len(p))
	if cut <= 0 {
		// A single sequence is longer than p holds (a very long OSC/string
		// report): deliver what fits rather than stall the caller forever.
		cut = min(len(r.pending), len(p))
	}
	n := copy(p, r.pending[:cut])
	r.pending = r.pending[n:]
	return n, nil
}

// takeAnswers takes the terminal's answers that begin with prefix out of what
// was read, and passes on what read makes of them.
func (r *escapeReader) takeAnswers(prefix string, to chan bool, read func(seq []byte) (value, ok bool)) {
	for from := 0; ; {
		i := bytes.Index(r.pending[from:], []byte(prefix))
		if i < 0 {
			return
		}
		from += i
		l, whole := escapeLen(r.pending[from:])
		if !whole {
			return
		}
		if value, ok := read(r.pending[from : from+l]); ok {
			select {
			case to <- value:
			default: // the last one was not read yet
			}
		}
		r.pending = append(r.pending[:from:from], r.pending[from+l:]...)
	}
}

// finishTail holds an incomplete sequence or letter at the tail until the rest
// arrives, for a bounded time so a lone ESC (the Esc key) is never delayed for
// long. It takes no more than that rest, and nothing from limit bytes on, except
// to finish the mark of a paste.
func (r *escapeReader) finishTail(limit int) {
	for one := make([]byte, 1); ; {
		wait, incomplete := incompleteEscapeTail(r.pending)
		if !incomplete && cutLetter(r.pending) {
			wait, incomplete = loneEscWait, true
		}
		if !incomplete || len(r.pending) >= limit && !cutPasteMark(r.pending) || !waitReadable(r.f.Fd(), wait) {
			return
		}
		n, err := r.f.Read(one)
		r.pending = append(r.pending, one[:n]...)
		if err != nil {
			return
		}
	}
}

// cutLetter reports whether b ends inside a letter of several bytes.
func cutLetter(b []byte) bool {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			return !utf8.FullRune(b[i:])
		}
	}
	return false
}

// cutPasteMark reports whether b ends inside the mark that begins or ends a paste.
func cutPasteMark(b []byte) bool {
	i := bytes.LastIndexByte(b, 0x1b)
	return i >= 0 && len(b)-i < len(pasteEnds) &&
		(strings.HasPrefix(pasteBegins, string(b[i:])) || strings.HasPrefix(pasteEnds, string(b[i:])))
}

// incompleteEscapeTail reports whether b ends with an ESC-started escape
// sequence that is not yet complete, and how long to wait for the rest. It
// scans from the start so an ESC byte inside an OSC/DCS string body does not
// end the scan early.
func incompleteEscapeTail(b []byte) (time.Duration, bool) {
	pos := 0
	for pos < len(b) {
		i := bytes.IndexByte(b[pos:], 0x1b)
		if i < 0 {
			return 0, false
		}
		pos += i
		l, ok := escapeLen(b[pos:])
		if !ok {
			if len(b)-pos == 1 {
				return loneEscWait, true
			}
			return partialSeqWait, true
		}
		pos += l
	}
	return 0, false
}

// completeEscape reports whether s (starting with ESC) is a complete escape
// sequence.
func completeEscape(s []byte) bool {
	_, ok := escapeLen(s)
	return ok
}

// escapeLen returns the length of the escape sequence starting at s[0] (ESC),
// and ok=true when it is complete; ok=false means more bytes are needed.
func escapeLen(s []byte) (int, bool) {
	if len(s) == 0 {
		return 0, true
	}
	if s[0] != 0x1b {
		return 1, true
	}
	if len(s) < 2 {
		return 0, false
	}
	switch s[1] {
	case '[': // CSI
		if len(s) >= 3 && s[2] == 'M' {
			if len(s) >= 6 {
				return 6, true // X10 mouse: ESC [ M Cb Cx Cy
			}
			return 0, false
		}
		for j := 2; j < len(s); j++ {
			c := s[j]
			if c >= 0x40 && c <= 0x7e {
				return j + 1, true // final byte
			}
			if c >= 0x20 && c <= 0x3f {
				continue // parameter / intermediate byte
			}
			return j + 1, true // malformed CSI: stop waiting
		}
		return 0, false
	case 'O': // SS3: ESC O <final>
		if len(s) >= 3 {
			return 3, true
		}
		return 0, false
	case ']', 'P', '_', '^', 'X': // string sequences: BEL or ST ends them
		body := s[2:]
		if k := bytes.IndexByte(body, 0x07); k >= 0 {
			return 2 + k + 1, true
		}
		if k := bytes.Index(body, []byte{0x1b, '\\'}); k >= 0 {
			return 2 + k + 2, true // ESC ] ... ESC \ : 2 + k bytes body + ST
		}
		return 0, false
	}
	// ESC followed by another byte: Alt+key, or ESC ESC.
	return 2, true
}

// safeCut returns the largest prefix length <= limit that does not end in the
// middle of an ESC-started escape sequence. It may return 0 when a sequence
// starts at index 0 and is longer than limit.
func safeCut(b []byte, limit int) int {
	if limit <= 0 {
		return 0
	}
	pos := 0
	for pos < len(b) {
		if b[pos] != 0x1b {
			pos++
			if pos >= limit {
				return min(limit, len(b))
			}
			continue
		}
		l, ok := escapeLen(b[pos:])
		if !ok || pos+l > limit {
			return pos // cut before the sequence; it completes in the next chunk
		}
		pos += l
	}
	return len(b)
}

// inputEscapeOptions returns the input reader that keeps escape sequences
// whole: it wraps stdin when it is a terminal, else the /dev/tty input
// bubbletea would have opened itself (so stdin can be piped while the terminal
// drives the UI). cleanup closes a terminal opened here. When no terminal is
// available it returns ok=false and bubbletea's default handling is left
// alone.
func inputEscapeOptions(in *os.File) (r io.Reader, cleanup func(), ok bool) {
	if in != nil && isTerminalFd(in.Fd()) {
		return newEscapeReader(in), func() {}, true
	}
	if f := openTerminalInput(); f != nil {
		return newEscapeReader(f), func() { _ = f.Close() }, true
	}
	return nil, nil, false
}
