// Package termtext keeps text from outside (names on disk, model text,
// command output, other clients) from driving the person's terminal.
//
// Filter is for everything that is about to be drawn: only colours survive.
// Printable is for a name or a command the person should judge: what is
// hidden in it is written out.
// Visible is for a prompt about to be sent: what is hidden in it is removed.
package termtext

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

// Printable shows untrusted text as it is, on one line: control and invisible
// formatting characters, which could hide part of it, are written as escapes.
// Letters of every script, combining marks and emoji stay.
func Printable(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r == utf8.RuneError || !unicode.IsGraphic(r) || invisible(r) }) {
		return s
	}
	var b strings.Builder
	prev := rune(0)
	for len(s) > 0 {
		r, size, hidden := next(s, prev)
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == utf8.RuneError:
			b.WriteRune(r)
		case !hidden && (unicode.IsGraphic(r) || invisible(r)):
			b.WriteString(s[:size])
		case r > 0xffff:
			fmt.Fprintf(&b, `\U%08x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
		if !hidden {
			prev = r
		}
		s = s[size:]
	}
	return b.String()
}

// Filter drops from text what could move the cursor, set the clipboard or the
// title, or reorder the line: escape sequences other than colours and styles
// (SGR), C0 and C1 control characters except newline and tab, and
// bidirectional overrides. What it drops has no width, so a layout measured
// before still fits. Bytes that are not UTF-8 become U+FFFD.
func Filter(s string) string { return filter(s, "") }

// Settle is Filter for text that is still to be laid out: what is measured is
// then what is drawn. The control characters in keep stay, and sequences that
// end in one of them, as the program's own marks do.
func Settle(s, keep string) string { return filter(s, keep) }

func filter(s, keep string) string {
	var b strings.Builder
	from := 0 // s[from:i] is to be copied
	ends := stringEnds{at: -1}
	for i := 0; i < len(s); {
		c := s[i]
		if c >= 0x20 && c < 0x7f || c == '\n' || c == '\t' {
			i++
			continue
		}
		if c < utf8.RuneSelf && c != 0x1b && strings.IndexByte(keep, c) >= 0 {
			i++
			continue
		}
		n, with := 1, "" // drop n bytes, write with
		switch {
		case c == 0x1b:
			var colour bool
			if n, colour = escape(s, i, &ends); colour || n > 2 && s[i+1] == '[' && strings.IndexByte(keep, s[i+n-1]) >= 0 {
				i += n
				continue
			}
		case c >= utf8.RuneSelf:
			r, size := utf8.DecodeRuneInString(s[i:])
			switch {
			case r == utf8.RuneError && size == 1:
				with = "\uFFFD"
			case !drives(r):
				i += size
				continue
			}
			n = size
		}
		if b.Cap() == 0 {
			b.Grow(len(s))
		}
		b.WriteString(s[from:i])
		b.WriteString(with)
		i += n
		from = i
	}
	if from == 0 {
		return s
	}
	b.WriteString(s[from:])
	return b.String()
}

// emojiJoins are the characters that draw several emoji as one.
const emojiJoins = "\u200d\ufe0f\u20e3\U0001f3fb\U0001f3fc\U0001f3fd\U0001f3fe\U0001f3ff"

// NoWrap keeps each line with joined emoji on its row. Terminals disagree on
// their width; a row that is wider than was measured would go on in the next
// one and shift the rest of the screen, so the terminal cuts it instead.
func NoWrap(screen string) string {
	if !strings.ContainsAny(screen, emojiJoins) {
		return screen
	}
	lines := strings.Split(screen, "\n")
	for i, l := range lines {
		if strings.ContainsAny(l, emojiJoins) {
			lines[i] = "\x1b[?7l" + l + "\x1b[?7h"
		}
	}
	return strings.Join(lines, "\n")
}

// drives reports whether a character that is not ASCII can act on a terminal
// or reorder what it shows.
func drives(r rune) bool {
	return r < 0xa0 || // C1
		r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || // bidi
		r == 0x2028 || r == 0x2029 // line separators
}

// escape measures the escape sequence at s[at:]. keep is true for a colour.
func escape(s string, at int, ends *stringEnds) (n int, keep bool) {
	rest := s[at:]
	if len(rest) == 1 {
		return 1, false
	}
	switch c := rest[1]; {
	case c == '[':
		i, plain := 2, true
		for ; i < len(rest) && rest[i] >= 0x20 && rest[i] <= 0x3f; i++ {
			plain = plain && (rest[i] >= '0' && rest[i] <= ';')
		}
		if i == len(rest) || rest[i] < 0x40 || rest[i] > 0x7e {
			return i, false // cut short: the rest is text
		}
		return i + 1, plain && rest[i] == 'm'
	case strings.IndexByte("]PX^_", c) >= 0:
		// A string runs to its end mark. One without an end on its line would
		// swallow all that follows, so only its start is dropped.
		if end := ends.after(s, at+2); end > 0 {
			return end - at, false
		}
		return 2, false
	case c >= 0x20 && c <= 0x2f: // charsets and the like
		i := 2
		for i < len(rest) && rest[i] >= 0x20 && rest[i] <= 0x2f {
			i++
		}
		if i < len(rest) && rest[i] >= 0x30 && rest[i] <= 0x7e {
			i++
		}
		return i, false
	case c >= 0x30 && c <= 0x7e:
		return 2, false
	}
	return 1, false
}

// stringEnds finds where OSC, DCS and similar strings end. It remembers the
// last answer, so many starts on one line cost one search.
type stringEnds struct{ at, end int }

// after returns the index just past the first end mark at or after i on its
// line, or 0.
func (e *stringEnds) after(s string, i int) int {
	if e.at >= 0 && i <= e.at {
		return e.end
	}
	e.at, e.end = len(s), 0
	for ; i < len(s); i++ {
		switch {
		case s[i] == '\n':
			e.at = i
			return 0
		case s[i] == '\a':
			e.at, e.end = i, i+1
			return e.end
		case s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\',
			s[i] == 0xc2 && i+1 < len(s) && s[i+1] == 0x9c:
			e.at, e.end = i, i+2
			return e.end
		}
	}
	return 0
}

// Writer filters what is written to a terminal.
type Writer struct {
	mu   sync.Mutex
	file *os.File
	w    io.Writer
	held string // the start of a sequence or character still incomplete
}

// Terminal returns w filtered when it is a terminal. A file, a pipe or
// anything else is returned as it is: programs read those.
func Terminal(w io.Writer) io.Writer {
	if f, ok := w.(*os.File); ok && f != nil && term.IsTerminal(f.Fd()) {
		return &Writer{file: f, w: f}
	}
	return w
}

// File returns the file under w, for code that asks about the terminal or
// draws on it by itself.
//
//go:noinline
func File(w io.Writer) (*os.File, bool) {
	if t, ok := w.(*Writer); ok {
		return t.file, t.file != nil
	}
	f, ok := w.(*os.File)
	return f, ok
}

// Width is the width of the terminal under w, 0 when there is none.
func Width(w io.Writer) int {
	if f, ok := File(w); ok {
		if width, _, err := term.GetSize(f.Fd()); err == nil {
			return max(0, width)
		}
	}
	return 0
}

// Fold breaks text between words for the terminal under w, which would break
// it anywhere. For a file or a pipe the text stays as it is, and so does a
// word longer than the terminal is wide, such as an address to copy. A command
// to copy stays on one row where it fits.
func Fold(w io.Writer, text string) string { return foldTo(text, Width(w)) }

func foldTo(text string, width int) string {
	if width <= 0 {
		return text
	}
	if strings.Contains(text, inCommand) { // its own ones stay
		return ansi.Wordwrap(text, width, "")
	}
	return strings.ReplaceAll(ansi.Wordwrap(keepCommands(text, width), width, ""), inCommand, " ")
}

// inCommand stands for a space inside a command while text is folded:
// Wordwrap does not break there.
const inCommand = "\u00a0"

// keepCommands joins the words of a command to copy, as in "Sign in: onlybash
// auth login codex · or …", which goes on to the "·" or the end of its line.
func keepCommands(text string, width int) string {
	const lead = ": onlybash "
	var b strings.Builder
	for {
		i := strings.Index(text, lead)
		if i < 0 {
			return b.String() + text
		}
		b.WriteString(text[:i+2])
		text = text[i+2:]
		command, _, _ := strings.Cut(text, "\n")
		command, _, _ = strings.Cut(command, " · ")
		if ansi.StringWidth(command) <= width {
			b.WriteString(strings.ReplaceAll(command, " ", inCommand))
		} else {
			b.WriteString(command)
		}
		text = text[len(command):]
	}
}

func (t *Writer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.held + string(p)
	cut := len(s) - unfinished(s)
	t.held = s[cut:]
	if _, err := io.WriteString(t.w, Filter(s[:cut])); err != nil {
		return 0, err
	}
	return len(p), nil
}

// unfinished is how many bytes at the end of s are the start of a colour or
// of a character whose rest may come with the next write.
func unfinished(s string) int {
	tail := s[max(0, len(s)-32):]
	if i := strings.LastIndexByte(tail, 0x1b); i >= 0 {
		seq := tail[i:]
		if len(seq) == 1 || seq[1] == '[' && strings.Trim(seq[2:], "0123456789;:") == "" {
			return len(seq)
		}
	}
	for n := 1; n < utf8.UTFMax && n <= len(tail); n++ {
		if c := tail[len(tail)-n]; utf8.RuneStart(c) {
			if c >= utf8.RuneSelf && !utf8.FullRuneInString(tail[len(tail)-n:]) {
				return n
			}
			break
		}
	}
	return 0
}
