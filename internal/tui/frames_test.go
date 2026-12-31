package tui

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// aScreen is a terminal as far as frames needs one: it keeps what each cell
// shows, with its style.
type aScreen struct {
	t             *testing.T
	width, height int
	cells         [][]string
	row, col      int
	top, bottom   int
	style         string
}

func newScreen(t *testing.T, width, height int) *aScreen {
	s := &aScreen{t: t, width: width, height: height, bottom: height}
	for range height {
		s.cells = append(s.cells, make([]string, width))
	}
	return s
}

func (s *aScreen) blank() []string { return make([]string, s.width) }

func (s *aScreen) Write(p []byte) (int, error) {
	state, rest := byte(0), string(p)
	for len(rest) > 0 {
		seq, width, n, next := ansi.DecodeSequence(rest, state, nil)
		state, rest = next, rest[n:]
		if width > 0 {
			if s.col+width > s.width {
				s.t.Fatalf("%q is written behind the end of row %d", seq, s.row)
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

func (s *aScreen) control(seq string) {
	last := seq[len(seq)-1]
	var a, b int
	_, _ = fmt.Sscanf(strings.TrimPrefix(seq, "\x1b["), "%d;%d", &a, &b)
	switch {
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
		if s.style += seq; seq == resetStyle || seq == "\x1b[0m" {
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
	case last == 'J':
		clear(s.cells[s.row][min(s.col, s.width-1):])
		for i := s.row + 1; i < s.height; i++ {
			s.cells[i] = s.blank()
		}
	default:
		s.t.Fatalf("%q is not known here", seq)
	}
}

func (s *aScreen) String() string {
	var b strings.Builder
	for i, r := range s.cells {
		fmt.Fprintf(&b, "%2d %q\n", i, strings.TrimRight(strings.Join(r, "|"), "|"))
	}
	return b.String()
}

// painter writes frames as Bubble Tea's renderer does.
type painter struct{ last []string }

func (p *painter) frame(width int, lines []string) []byte {
	var b bytes.Buffer
	b.WriteString(ansi.CursorHomePosition)
	for i, l := range lines {
		if i < len(p.last) && p.last[i] == l {
			if i < len(lines)-1 {
				b.WriteByte('\n')
			}
			continue
		}
		if i == 0 && p.last == nil {
			b.WriteByte('\r')
		}
		l = ansi.Truncate(l, width, "")
		if ansi.StringWidth(l) < width {
			l += ansi.EraseLineRight
		}
		b.WriteString(l)
		if i < len(lines)-1 {
			b.WriteString("\r\n")
		}
	}
	if len(p.last) > len(lines) {
		b.WriteString(ansi.EraseScreenBelow)
	}
	b.WriteString(ansi.CursorPosition(0, len(lines)))
	p.last = append([]string(nil), lines...)
	return b.Bytes()
}

// Whatever the frames are, the screen shows them.
func TestFramesShowTheSame(t *testing.T) {
	const width, height = 24, 12
	parts := []string{"a", "the word", " ", "   ", "é", "世界", "👩‍👧", "e\u0301", "שלום", "●", "\x1b[1mbold\x1b[m", "\x1b[31;1mred\x1b[0m", "\x1b[7m \x1b[m",
		"\x1b[2m\x1b[36mtwo\x1b[m", "123456789012", "│"}
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 1))
		line := func() string {
			var l string
			for range r.IntN(6) {
				l += parts[r.IntN(len(parts))]
			}
			return l
		}
		var f frames
		var p painter
		var lines []string
		screen := newScreen(t, width, height)
		for range height {
			lines = append(lines, line())
		}
		for step := range 40 {
			switch r.IntN(8) {
			case 0: // all lines move
				n := 1 + r.IntN(3)
				lines = append(append([]string(nil), lines[min(n, len(lines)-1):]...), line())
			case 1:
				lines = append([]string{line()}, lines[:len(lines)-1]...)
			case 2: // some do
				if at := r.IntN(len(lines)); at+1 < len(lines) {
					lines = append(append(append([]string(nil), lines[:at]...), lines[at+1:]...), line())
				}
			case 3:
				if len(lines) < height {
					lines = append(lines, line())
				}
			case 4:
				if len(lines) > 2 {
					lines = lines[:len(lines)-1]
				}
			case 5:
				p.last = nil // as after ctrl+l and another size
			default:
				at := r.IntN(len(lines))
				lines = append([]string(nil), lines...)
				if l := lines[at]; r.IntN(2) == 0 && !strings.Contains(l, "\x1b") {
					lines[at] = l + "x"
				} else {
					lines[at] = line()
				}
			}
			anew := p.last == nil
			frame := p.frame(width, lines)
			short := f.shorter(frame)
			most := len(frame)
			if anew { // tmux forgets which rows it broke only when they are erased first
				most += len(eraseBelow)
				if !bytes.HasPrefix(short, []byte(ansi.CursorHomePosition+eraseBelow)) {
					t.Fatalf("seed %d, step %d: a frame for another size does not erase first: %q", seed, step, short)
				}
			}
			// Longer only where Bubble Tea's frame loses its last line.
			if len(short) > most && !bytes.Contains(frame, []byte(eraseBelow)) {
				t.Fatalf("seed %d, step %d: %d bytes became %d", seed, step, len(frame), len(short))
			}
			_, _ = screen.Write(short)
			want := newScreen(t, width, height)
			_, _ = want.Write(new(painter).frame(width, lines))
			if screen.String() != want.String() {
				t.Fatalf("seed %d, step %d: after\n%q\nthe screen is\n%s\nand not\n%s", seed, step, short, screen, want)
			}
		}
	}
}

// What a person does over a slow line stays in its bounds: the numbers are
// bytes, not times.
func TestFramesAreShort(t *testing.T) {
	m := historyModel(styledOpts(), 100)
	var f frames
	var p painter
	draw := func() int {
		return len(f.shorter(p.frame(m.width, strings.Split(m.View(), "\n"))))
	}
	draw()
	press := func(k tea.KeyMsg) int {
		next, _ := m.Update(k)
		m = next.(model)
		return draw()
	}
	for _, r := range "a prompt that is a little longer than the last one was" {
		if n := press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}); n > 200 {
			t.Errorf("the key %q took %d bytes, at most 200", r, n)
		}
	}
	m.running, m.history = true, append(m.history, "a line more\n")
	if n := draw(); n > 500 {
		t.Errorf("one line more took %d bytes, at most 500", n)
	}
}
