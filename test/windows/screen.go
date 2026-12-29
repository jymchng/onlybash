//go:build e2e

// Package windows walks through the real program on Windows as a person meets
// it: in cmd and PowerShell, in a pseudo console, with a stand-in model
// (card #516). docs/BRANCHING.md says how to run it.
package windows

import (
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// cell is one place on the screen; an empty text belongs to the wide
// character on its left.
type cell struct{ text, look string }

// screen is as much of a terminal as a pseudo console needs: that draws the
// whole screen itself and sends the result.
type screen struct {
	mu                    sync.Mutex
	width, height         int
	rows                  [][]cell
	x, y                  int
	savedX, savedY        int
	top, bottom           int // the rows that scroll
	look                  string
	left                  []byte // the start of a sequence whose end is still to come
	answer                func(string)
	title, copied, notice string
	bells                 int
}

func newScreen(width, height int, answer func(string)) *screen {
	s := &screen{width: width, height: height, bottom: height - 1, answer: answer}
	for range height {
		s.rows = append(s.rows, s.blank())
	}
	return s
}

func (s *screen) blank() []cell {
	row := make([]cell, s.width)
	for i := range row {
		row[i].text = " "
	}
	return row
}

// show is the text on the screen without the empty rows at its end, with the
// colours when asked for.
func (s *screen) show(colours bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	for _, row := range s.rows {
		end := len(row)
		for end > 0 && row[end-1].text == " " && (!colours || row[end-1].look == "") {
			end--
		}
		look := ""
		for _, c := range row[:end] {
			if colours && c.look != look {
				look = c.look
				b.WriteString("\x1b[0m" + look)
			}
			b.WriteString(c.text)
		}
		if look != "" {
			b.WriteString("\x1b[0m")
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := append(s.left, p...)
	for len(in) > 0 {
		n := s.next(in)
		if n == 0 {
			break
		}
		in = in[n:]
	}
	s.left = append([]byte(nil), in...)
	return len(p), nil
}

// next takes one character or sequence and says how long it was, 0 when its
// end is missing.
func (s *screen) next(in []byte) int {
	switch c := in[0]; {
	case c == 0x1b:
		return s.escape(in)
	case c == '\r':
		s.x = 0
	case c == '\n':
		s.down()
	case c == '\b':
		s.x = max(0, s.x-1)
	case c == '\t':
		s.x = min(s.width-1, s.x/8*8+8)
	case c == '\a':
		s.bells++
	case c < ' ':
	default:
		if !utf8.FullRune(in) {
			return 0
		}
		r, n := utf8.DecodeRune(in)
		s.put(string(r))
		return n
	}
	return 1
}

func (s *screen) put(text string) {
	w := ansi.StringWidth(text)
	if w == 0 { // it joins the character before it
		if s.x > 0 {
			s.rows[s.y][s.x-1].text += text
		}
		return
	}
	if s.x+w > s.width { // the cursor waits behind a full row
		s.x = 0
		s.down()
	}
	s.rows[s.y][s.x] = cell{text, s.look}
	for i := 1; i < w; i++ {
		s.rows[s.y][s.x+i] = cell{"", s.look}
	}
	s.x += w
}

func (s *screen) down() {
	if s.y == s.bottom {
		s.scroll(1)
	} else if s.y < s.height-1 {
		s.y++
	}
}

func (s *screen) scroll(n int) {
	for range n {
		copy(s.rows[s.top:s.bottom], s.rows[s.top+1:s.bottom+1])
		s.rows[s.bottom] = s.blank()
	}
	for range -n {
		copy(s.rows[s.top+1:s.bottom+1], s.rows[s.top:s.bottom])
		s.rows[s.top] = s.blank()
	}
}

func (s *screen) escape(in []byte) int {
	if len(in) < 2 {
		return 0
	}
	switch in[1] {
	case '[':
		for i := 2; i < len(in); i++ {
			if in[i] >= '@' && in[i] <= '~' {
				s.control(string(in[2:i]), in[i])
				return i + 1
			}
		}
		return 0
	case ']', 'P', '_', '^':
		for i := 2; i < len(in); i++ {
			if in[i] == '\a' {
				s.command(string(in[2:i]))
				return i + 1
			}
			if in[i] == '\\' && in[i-1] == 0x1b {
				s.command(string(in[2 : i-1]))
				return i + 1
			}
		}
		return 0
	case '7':
		s.savedX, s.savedY = s.x, s.y
	case '8':
		s.x, s.y = s.savedX, s.savedY
	case 'M':
		if s.y == s.top {
			s.scroll(-1)
		} else {
			s.y = max(0, s.y-1)
		}
	case '(', ')':
		if len(in) < 3 {
			return 0
		}
		return 3
	}
	return 2
}

func (s *screen) command(text string) {
	kind, rest, _ := strings.Cut(text, ";")
	switch kind {
	case "0", "2":
		s.title = rest
	case "52":
		s.copied = rest
	case "9", "99", "777":
		s.notice = rest
	}
}

func (s *screen) control(args string, final byte) {
	var n []int
	for part := range strings.SplitSeq(args, ";") {
		i, _ := strconv.Atoi(part)
		n = append(n, i)
	}
	first, count := n[0], max(1, n[0])
	private := strings.HasPrefix(args, "?") || strings.HasPrefix(args, ">")
	erase := func(y, from, to int) {
		for i := max(0, from); i < min(to, s.width); i++ {
			s.rows[y][i] = cell{" ", s.look}
		}
	}
	switch final {
	case 'A':
		s.y -= count
	case 'B', 'e':
		s.y += count
	case 'C', 'a':
		s.x += count
	case 'D':
		s.x -= count
	case 'E':
		s.x, s.y = 0, s.y+count
	case 'F':
		s.x, s.y = 0, s.y-count
	case 'G', '`':
		s.x = count - 1
	case 'd':
		s.y = count - 1
	case 'H', 'f':
		s.y, s.x = count-1, 0
		if len(n) > 1 {
			s.x = max(1, n[1]) - 1
		}
	case 'J':
		from, to := 0, s.height
		switch first {
		case 0:
			erase(s.y, s.x, s.width)
			from = s.y + 1
		case 1:
			erase(s.y, 0, s.x+1)
			to = s.y
		}
		for y := from; y < to; y++ {
			erase(y, 0, s.width)
		}
	case 'K':
		switch first {
		case 0:
			erase(s.y, s.x, s.width)
		case 1:
			erase(s.y, 0, s.x+1)
		default:
			erase(s.y, 0, s.width)
		}
	case 'X':
		erase(s.y, s.x, s.x+count)
	case '@', 'P':
		row, x := s.rows[s.y], min(s.x, s.width-1)
		count = min(count, s.width-x)
		if final == '@' {
			copy(row[x+count:], row[x:])
			erase(s.y, x, x+count)
		} else {
			copy(row[x:], row[x+count:])
			erase(s.y, s.width-count, s.width)
		}
	case 'L', 'M':
		if s.y < s.top || s.y > s.bottom {
			break
		}
		top := s.top
		s.top, count = s.y, min(s.height, count)
		if final == 'L' {
			count = -count
		}
		s.scroll(count)
		s.top = top
	case 'S':
		s.scroll(min(s.height, count))
	case 'T':
		s.scroll(-min(s.height, count))
	case 'r':
		if private {
			break
		}
		s.top, s.bottom = min(count, s.height)-1, s.height-1
		if len(n) > 1 && n[1] > 0 {
			s.bottom = min(n[1], s.height) - 1
		}
		s.x, s.y = 0, 0
	case 's':
		s.savedX, s.savedY = s.x, s.y
	case 'u':
		if args == "" {
			s.x, s.y = s.savedX, s.savedY
		}
	case 'm':
		if private {
			break
		}
		if first == 0 {
			s.look = ""
		}
		if args != "" && args != "0" {
			s.look += "\x1b[" + args + "m"
		}
	case 'h', 'l':
		if strings.HasPrefix(args, "?1049") { // another screen, empty
			for i := range s.rows {
				s.rows[i] = s.blank()
			}
		}
	case 'c':
		if args == "" || args == "0" {
			s.answer("\x1b[?62;22;52c")
		}
	case 'n':
		if args == "6" {
			s.answer("\x1b[" + strconv.Itoa(s.y+1) + ";" + strconv.Itoa(s.x+1) + "R")
		}
	}
	s.x, s.y = max(0, min(s.x, s.width-1)), max(0, min(s.y, s.height-1))
}

// resize keeps what fits; the pseudo console draws the rest again.
func (s *screen) resize(width, height int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.rows
	s.width, s.height, s.rows = width, height, nil
	s.top, s.bottom = 0, height-1
	for i := range height {
		row := s.blank()
		if i < len(old) {
			copy(row, old[i])
		}
		s.rows = append(s.rows, row)
	}
	s.x, s.y = min(s.x, width-1), min(s.y, height-1)
}
