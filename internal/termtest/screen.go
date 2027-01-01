// Package termtest has a small terminal for tests: it draws what the TUI
// writes. Only tests import it.
package termtest

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Screen is a terminal as far as the TUI needs one: it keeps what each cell
// shows, with its style. It is not safe for concurrent use.
type Screen struct {
	Wraps bool // text behind the end of a row goes on in the next, as before the TUI has the screen

	t             testing.TB
	width, height int
	cells         [][]string
	row, col      int
	top, bottom   int
	style         string
	part          []byte // the begin of a sequence that is not whole yet
}

// New returns an empty screen; t fails for what it does not know, but goes on.
func New(t testing.TB, width, height int) *Screen {
	s := &Screen{t: t, width: width, height: height, bottom: height}
	for range height {
		s.cells = append(s.cells, make([]string, width))
	}
	return s
}

func (s *Screen) blank() []string { return make([]string, s.width) }

func (s *Screen) Write(p []byte) (int, error) {
	s.part = append(s.part, p...)
	whole := wholePart(s.part)
	state, rest := byte(0), string(s.part[:whole])
	s.part = append([]byte(nil), s.part[whole:]...)
	for len(rest) > 0 {
		if strings.HasPrefix(rest, "\x1b]") { // DecodeSequence takes a byte of a letter in it for its end
			_, rest, _ = strings.Cut(rest, "\a")
			continue
		}
		seq, width, n, next := ansi.DecodeSequence(rest, state, nil)
		state, rest = next, rest[n:]
		if width > 0 {
			if s.col+width > s.width && s.Wraps {
				s.control("\r")
				s.control("\n")
			}
			if s.col+width > s.width {
				s.t.Errorf("%q is written behind the end of row %d", seq, s.row)
				continue
			}
			s.cells[s.row][s.col] = s.style + seq
			for i := 1; i < width; i++ {
				s.cells[s.row][s.col+i] = "wide"
			}
			s.col += width
			continue
		}
		if seq[0] >= 0x80 && s.col > 0 { // combines with what is before it
			s.cells[s.row][s.col-1] += seq
			continue
		}
		s.control(seq)
	}
	return len(p), nil
}

// wholePart is how much of b does not end in the middle of a character or of
// a sequence.
func wholePart(b []byte) int {
	n := len(b)
	for i := 1; i < utf8.UTFMax && i <= n; i++ {
		if utf8.RuneStart(b[n-i]) {
			if !utf8.FullRune(b[n-i:]) {
				n -= i
			}
			break
		}
	}
	at := bytes.LastIndexByte(b[:n], 0x1b)
	if at > 0 && b[at-1] == 0x1b {
		at--
	}
	if at < 0 {
		return n
	}
	seq := b[at:n]
	switch {
	case len(seq) == 1:
		return at
	case seq[1] == '[':
		if bytes.IndexFunc(seq[2:], func(r rune) bool { return r >= 0x40 }) < 0 {
			return at
		}
	case seq[1] == ']':
		if bytes.IndexByte(seq, 7) < 0 {
			return at
		}
	}
	return n
}

// Row is the text of a row.
func (s *Screen) Row(i int) string {
	var b strings.Builder
	for _, c := range s.cells[i] {
		switch c {
		case "":
			b.WriteByte(' ')
		case "wide":
		default:
			b.WriteString(ansi.Strip(c))
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// Text is what all rows show.
func (s *Screen) Text() string {
	rows := make([]string, s.height)
	for i := range rows {
		rows[i] = s.Row(i)
	}
	return strings.Join(rows, "\n")
}

func (s *Screen) control(seq string) {
	last := seq[len(seq)-1]
	var a, b int
	_, _ = fmt.Sscanf(strings.TrimPrefix(seq, "\x1b["), "%d;%d", &a, &b)
	switch {
	case strings.HasPrefix(seq, "\x1b]"), strings.HasPrefix(seq, "\x1b[?"), strings.HasPrefix(seq, "\x1b[>"), strings.HasPrefix(seq, "\x1b[="), seq == "\a",
		strings.HasPrefix(seq, "\x1b[") && strings.IndexByte("cnt", last) >= 0: // titles, modes and questions
	case seq == "\n":
		if s.row == s.bottom-1 {
			copy(s.cells[s.top:s.bottom], s.cells[s.top+1:s.bottom])
			s.cells[s.bottom-1] = s.blank()
		} else if s.row < s.height-1 {
			s.row++
		}
	case seq == "\r":
		s.col = 0
	case seq == "\x1bM":
		if s.row == s.top {
			copy(s.cells[s.top+1:s.bottom], s.cells[s.top:s.bottom-1])
			s.cells[s.top] = s.blank()
		} else if s.row > 0 {
			s.row--
		}
	case last == 'm':
		if s.style += seq; seq == "\x1b[m" || seq == "\x1b[0m" {
			s.style = ""
		}
	case last == 'H':
		s.row, s.col = min(max(a, 1), s.height)-1, min(max(b, 1), s.width)-1
	case last == 'r':
		s.top, s.bottom, s.row, s.col = 0, s.height, 0, 0
		if a > 0 {
			s.top, s.bottom = a-1, b
		}
	case last == 'K':
		clear(s.cells[s.row][min(s.col, s.width-1):])
	case seq == "\x1b[2J":
		for i := range s.cells {
			s.cells[i] = s.blank()
		}
	case last == 'J':
		clear(s.cells[s.row][min(s.col, s.width-1):])
		for i := s.row + 1; i < s.height; i++ {
			s.cells[i] = s.blank()
		}
	default:
		s.t.Errorf("%q is not known here", seq) // not Fatalf: it may be another goroutine
	}
}

func (s *Screen) String() string {
	var b strings.Builder
	for i, r := range s.cells {
		fmt.Fprintf(&b, "%2d %q\n", i, strings.TrimRight(strings.Join(r, "|"), "|"))
	}
	return b.String()
}
