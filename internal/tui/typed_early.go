package tui

import (
	"bytes"
	"time"
)

// What a person types while the program starts waits in the terminal, which
// still has the shell's modes: there Enter is the end of a line, "\n", and that
// is Ctrl+J to the prompt, a new line in the draft. So a prompt typed and sent
// during the start was never sent.

// begin is called when the terminal has the program's modes and before the first
// read: what can be read now was typed before.
func (r *escapeReader) begin() {
	if r != nil {
		r.early = waitReadable(r.f.Fd(), 0)
	}
}

// takeEarly reads the rest of what was typed before the program had the terminal
// and gives it its Enter back.
func (r *escapeReader) takeEarly() {
	if !r.early {
		return
	}
	r.early = false
	for buf := make([]byte, 4096); waitReadable(r.f.Fd(), time.Millisecond); {
		n, err := r.f.Read(buf)
		r.pending = append(r.pending, buf[:n]...)
		if n == 0 || err != nil {
			break
		}
	}
	r.pending = earlyEnter(r.pending)
}

// earlyEnter makes the end of one line the Enter that it was. Several lines may
// be a paste, which nothing marks as one yet: they stay a draft, so that nothing
// is sent line by line.
func earlyEnter(b []byte) []byte {
	line := bytes.TrimRight(b, "\n")
	if len(line) == len(b) || len(line) == 0 || bytes.IndexByte(line, '\n') >= 0 {
		return b
	}
	return append(line[:len(line):len(line)], '\r')
}
