package tui

// Fewer bytes for a frame (card #513). Bubble Tea writes each line that
// changed whole, and when the conversation moves up by one line, all of them.
// Over a slow line a key then waits behind the frames before it. frames knows
// what is on the screen: lines that moved are moved by the terminal, and of
// a line that changed only the part that did is written.
//
// A character's width is the terminal's to say, so a place inside a line is
// only counted over ASCII; from the first other character on, a line that
// changed is written to its end.

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type frames struct {
	rows  []string // what each row shows, without the erasing at its end
	known bool
}

const (
	eraseRight = "\x1b[K"
	eraseBelow = "\x1b[J"
	resetStyle = "\x1b[m"
)

// forget is for a screen that something else wrote on.
func (f *frames) forget() { f.rows, f.known = nil, false }

// shorter is p, a write of Bubble Tea's renderer to the alternate screen, in
// fewer bytes. What is no frame comes back as it is.
func (f *frames) shorter(p []byte) []byte {
	body, ok := bytes.CutPrefix(p, []byte(ansi.CursorHomePosition))
	if !ok || len(body) == 0 {
		if bytes.Contains(p, []byte(ansi.EraseEntireScreen)) || bytes.Contains(p, []byte(eraseBelow)) {
			f.forget()
		}
		return p
	}
	lines := strings.Split(string(body), "\n")
	last := len(lines) - 1
	end := ansi.CursorPosition(0, len(lines))
	if lines[last], ok = strings.CutSuffix(lines[last], end); !ok {
		f.forget()
		return p
	}
	var below bool
	lines[last], below = strings.CutSuffix(lines[last], eraseBelow)
	first, anew := strings.CutPrefix(lines[0], "\r") // as after another size
	if lines[0] = first; anew {
		f.known = false
	}
	old := f.rows
	rows := make([]string, len(lines), max(len(lines), len(old)))
	painted := make([]bool, len(lines)) // with more behind it to erase
	whole, raw := true, lines[last]
	for i, l := range lines {
		l, returned := strings.CutSuffix(l, "\r")
		l, erased := strings.CutSuffix(l, eraseRight)
		if l == "" && !returned && !erased {
			if whole = false; i < len(old) {
				rows[i] = old[i]
			}
			continue
		}
		rows[i], painted[i] = l, erased
	}
	if !below && len(old) > len(rows) {
		rows = append(rows, old[len(rows):]...)
	}
	known := f.known
	f.rows, f.known = rows, known || whole
	if anew && whole {
		// A frame for the size before may have been too wide for the terminal.
		// tmux keeps the mark that a row goes on in the next one when the row is
		// only written over, and then copies the two as one line.
		p = []byte(ansi.CursorHomePosition + eraseBelow + string(body))
	}
	// Bubble Tea erases what is below with the cursor on the last line, which
	// takes the line itself where it was skipped, and its last cell where it
	// is full.
	lost := below && !painted[last]
	if !known {
		if lost && raw != "" { // erase first
			at := len(p) - len(end) - len(eraseBelow) - len(raw)
			return []byte(string(p[:at]) + eraseBelow + raw + end)
		}
		return p
	}
	var b strings.Builder
	old = moveRows(&b, old, rows[:len(lines)])
	for i := range lines {
		was := ""
		if i < len(old) {
			was = old[i]
		}
		if rows[i] != was {
			changeRow(&b, i, was, rows[i], painted[i])
		}
	}
	if below && len(old) > len(lines) {
		b.WriteString(goTo(len(lines), 0) + eraseBelow)
	}
	if b.Len() == 0 {
		return nil
	}
	if b.WriteString(end); b.Len() >= len(p) && !lost {
		return p
	}
	return []byte(b.String())
}

// goTo puts the cursor there, both counted from 0.
func goTo(row, col int) string {
	if col == 0 {
		return "\x1b[" + strconv.Itoa(row+1) + "H"
	}
	return "\x1b[" + strconv.Itoa(row+1) + ";" + strconv.Itoa(col+1) + "H"
}

// moveRows has the terminal move the lines that stand higher or lower than
// before, where that saves something, and returns what the rows show then.
func moveRows(b *strings.Builder, old, rows []string) []string {
	n := min(len(old), len(rows))
	from, to := 0, n
	for from < n && old[from] == rows[from] {
		from++
	}
	for to > from && old[to-1] == rows[to-1] {
		to--
	}
	most, by, top, end := 40, 0, 0, 0 // moving itself takes about 30 bytes
	for k := from - to + 1; k < to-from; k++ {
		if k == 0 {
			continue
		}
		saved, start := 0, -1
		lo, hi := max(from, from-k), min(to, to-k)
		for i := lo; i <= hi; i++ {
			if i < hi && rows[i] == old[i+k] {
				if start < 0 {
					start, saved = i, 0
				}
				if rows[i] != old[i] {
					saved += len(rows[i])
				}
				continue
			}
			if start < 0 {
				continue
			}
			// The rows that the lines come from are written again.
			for j := range max(k, -k) {
				if at := i + j; k > 0 && rows[at] == old[at] {
					saved -= len(rows[at])
				} else if at = start - 1 - j; k < 0 && rows[at] == old[at] {
					saved -= len(rows[at])
				}
			}
			if saved > most {
				most, by, top, end = saved, k, start, i
			}
			start = -1
		}
	}
	if by == 0 {
		return old
	}
	out := append([]string(nil), old...)
	b.WriteString(resetStyle)
	if by > 0 { // up
		end += by
		b.WriteString("\x1b[" + strconv.Itoa(top+1) + ";" + strconv.Itoa(end) + "r" + goTo(end-1, 0) + strings.Repeat("\n", by))
		copy(out[top:end], old[top+by:end])
		clear(out[end-by : end])
	} else {
		top += by
		b.WriteString("\x1b[" + strconv.Itoa(top+1) + ";" + strconv.Itoa(end) + "r" + goTo(top, 0) + strings.Repeat("\x1bM", -by))
		copy(out[top-by:end], old[top:end+by])
		clear(out[top : top-by])
	}
	b.WriteString("\x1b[r")
	return out
}

// changeRow writes what of a row is new.
func changeRow(b *strings.Builder, row int, was, now string, erase bool) {
	tail := func() {
		if erase {
			b.WriteString(eraseRight)
		}
	}
	a, c := asciiOf(was), asciiOf(now)
	same := 0
	for same < len(a.cells) && same < len(c.cells) && a.at(was, same) == c.at(now, same) {
		same++
	}
	if same == len(c.cells) && same == len(a.cells) && a.whole && c.whole && a.style == c.style {
		return // it looks the same
	}
	if same == len(c.cells) && c.whole && c.style == "" { // the rest of the row goes
		if erase { // else it fills the row, and erasing would take its last cell
			b.WriteString(goTo(row, same) + eraseRight)
		}
		return
	}
	if same == len(c.cells) {
		b.WriteString(goTo(row, same) + c.style + now[c.end:])
		tail()
		return
	}
	b.WriteString(goTo(row, same) + c.cells[same].style)
	if a.whole && c.whole && len(a.cells) == len(c.cells) {
		end := len(c.cells)
		for end > same && a.at(was, end-1) == c.at(now, end-1) {
			end--
		}
		stop := c.cells[end-1]
		b.WriteString(now[c.cells[same].from : stop.from+1])
		if stop.style != "" {
			b.WriteString(resetStyle)
		}
		return
	}
	b.WriteString(now[c.cells[same].from:])
	tail()
}

// asciiRun is the ASCII characters at the start of a line, with their styles.
type asciiRun struct {
	cells []asciiCell
	whole bool   // the line has nothing else
	end   int    // where the line goes on
	style string // and in which style
}

type asciiCell struct {
	from  int
	style string // the sequences since the last reset
}

type cellLook struct {
	char  byte
	style string
}

func (c *asciiRun) at(line string, i int) cellLook {
	return cellLook{line[c.cells[i].from], c.cells[i].style}
}

func asciiOf(line string) (out asciiRun) {
	i := 0
	for i < len(line) {
		if c := line[i]; c >= 0x20 && c < 0x7f {
			if i+1 < len(line) && line[i+1] >= 0x80 {
				break // it may be the base of a combining character
			}
			out.cells = append(out.cells, asciiCell{i, out.style})
			i++
			continue
		}
		if !strings.HasPrefix(line[i:], "\x1b[") {
			break
		}
		n := 2
		for i+n < len(line) && (line[i+n] >= '0' && line[i+n] <= '9' || line[i+n] == ';' || line[i+n] == ':') {
			n++
		}
		if i+n >= len(line) || line[i+n] != 'm' {
			break
		}
		seq := line[i : i+n+1]
		if i += n + 1; seq == resetStyle || seq == "\x1b[0m" {
			out.style = ""
		} else {
			out.style += seq
		}
	}
	out.whole, out.end = i == len(line), i
	return out
}
