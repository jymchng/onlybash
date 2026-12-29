package tui

// Keys that a terminal sends in no other way: Shift+Enter is Enter to most of
// them until the program asks for more. Asked, they write a key as
// "ESC [ code ; modifiers u" (the kitty keyboard protocol) or
// "ESC [ 27 ; modifiers ; code ~" (xterm's modifyOtherKeys, also in tmux).
// Bubble Tea knows neither, so both are turned into what a terminal without
// them sends, with Shift+Enter as Alt+Enter, which breaks the line.

import (
	"bytes"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/termsetup"
	"github.com/jymchng/onlybash/internal/termtext"
)

const (
	// 1: keys that are ambiguous otherwise. 4: with the key of an English
	// keyboard, for Ctrl+C on a Cyrillic one.
	moreKeysOn   = "\x1b[=5;1u"
	moreKeysOff  = "\x1b[=0;1u"
	otherKeysOn  = "\x1b[>4;1m"
	otherKeysOff = "\x1b[>4m"
	altScreenOn  = "\x1b[?1049h"
	altScreenOff = "\x1b[?1049l"
)

// moreKeys is what asks this terminal for them, and what ends it; "" where
// that could be shown as text. modifyOtherKeys only goes where it is known:
// others may take it for underlined text.
func moreKeys(getenv func(string) string) (on, off string) {
	if t := getenv("TERM"); t == "" || t == "dumb" || t == "linux" {
		return "", ""
	}
	on, off = moreKeysOn, moreKeysOff
	if getenv("TMUX") != "" || strings.HasPrefix(getenv("TERM"), "tmux") || getenv("XTERM_VERSION") != "" || getenv("TERM_PROGRAM") == "WezTerm" {
		on, off = on+otherKeysOn, off+otherKeysOff
	}
	return on, off
}

// keyboardFile is the terminal, asked for those keys while it shows the
// program's own screen: an editor or a shell in between gets them as ever.
type keyboardFile struct {
	*os.File
	on, off string
	frames  frames
	guard   guard
	mouse   string // what turned the mouse on: Bubble Tea forgets it for an editor
}

func (f *keyboardFile) Write(p []byte) (int, error) {
	switch string(p) {
	case altScreenOn:
		f.frames.forget()
		f.guard.begin(f.File)
		_, _ = io.WriteString(f.File, altScreenOn+f.on+f.mouse)
		return len(p), nil
	case altScreenOff:
		_, _ = io.WriteString(f.File, f.off+altScreenOff)
		f.guard.end()
		return len(p), nil
	case ansi.SetButtonEventMouseMode, ansi.SetSgrExtMouseMode:
		if !strings.Contains(f.mouse, string(p)) {
			f.mouse += string(p)
		}
	}
	if short := f.frames.shorter(p); len(short) < len(p) {
		if _, err := f.File.Write(short); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	return f.File.Write(p)
}

// WriteString is what io.WriteString calls, instead of the file's own.
func (f *keyboardFile) WriteString(s string) (int, error) { return f.Write([]byte(s)) }

const pasteBegins, pasteEnds = "\x1b[200~", "\x1b[201~"

// plainKeys turns the keys of both forms in b into what other terminals send.
// Nothing inside a bracketed paste is a key; pasting says that b begins in one.
func plainKeys(b []byte, pasting *bool) []byte {
	if !*pasting && !bytes.Contains(b, []byte("\x1b[")) {
		return b
	}
	var out []byte
	for len(b) > 0 {
		if *pasting {
			i := bytes.Index(b, []byte(pasteEnds))
			if i < 0 {
				return append(out, b...)
			}
			out, b, *pasting = append(out, b[:i+len(pasteEnds)]...), b[i+len(pasteEnds):], false
			continue
		}
		i := bytes.Index(b, []byte("\x1b["))
		if i < 0 {
			break
		}
		out, b = append(out, b[:i]...), b[i:]
		n, whole := escapeLen(b)
		if !whole {
			break
		}
		seq := b[:n]
		b = b[n:]
		if string(seq) == pasteBegins {
			*pasting = true
		}
		out = append(out, plainKey(seq)...)
	}
	return append(out, b...)
}

// plainKey is plainKeys for one whole sequence.
func plainKey(seq []byte) []byte {
	last := seq[len(seq)-1]
	fields := strings.Split(string(seq[2:len(seq)-1]), ";")
	num := func(i, j int) int { // subfield j of field i, 0 for none
		if i >= len(fields) {
			return 0
		}
		sub := strings.Split(fields[i], ":")
		if j >= len(sub) {
			return 0
		}
		n, _ := strconv.Atoi(sub[j])
		return n
	}
	switch {
	case last == 'u' && num(0, 0) > 0:
		return keyBytes(num(0, 0), num(0, 1), num(0, 2), max(num(1, 0)-1, 0))
	case last == '~' && len(fields) == 3 && fields[0] == "27":
		return keyBytes(num(2, 0), 0, 0, max(num(1, 0)-1, 0))
	case len(fields) == 2 && strings.IndexByte("ABCDFHPQRS~", last) >= 0 && num(1, 0) > 1 && (num(1, 0)-1)&modLocks != 0:
		// An arrow with Num Lock on.
		mods := (num(1, 0) - 1) &^ modLocks
		if mods == 0 && last != '~' {
			return []byte{0x1b, '[', last}
		} else if mods == 0 {
			return []byte("\x1b[" + fields[0] + "~")
		}
		return []byte("\x1b[" + fields[0] + ";" + strconv.Itoa(mods+1) + string(last))
	}
	return seq
}

const (
	modShift = 1
	modAlt   = 2
	modCtrl  = 4
	modLocks = 64 | 128 // Caps Lock, Num Lock
)

// keypad are the keys of the number pad from 57399 on.
var keypad = []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", ".", "/", "*", "-", "+", "\r", "=", ",",
	"\x1b[D", "\x1b[C", "\x1b[A", "\x1b[B", "\x1b[5~", "\x1b[6~", "\x1b[H", "\x1b[F", "\x1b[2~", "\x1b[3~"}

// keyBytes is what a terminal sends for a key without either protocol. shifted
// is the character with Shift, base the key of an English keyboard there; 0
// when the terminal did not say.
func keyBytes(code, shifted, base, mods int) []byte {
	mods &^= modLocks
	if mods >= 8 {
		return nil // Super, Hyper, Meta: no key of ours
	}
	shift, alt, ctrl := mods&modShift != 0, mods&modAlt != 0, mods&modCtrl != 0
	esc := func(s string) []byte {
		if alt {
			return []byte("\x1b" + s)
		}
		return []byte(s)
	}
	const pad = 57399
	switch {
	case code == '\r' || code == pad+15:
		if shift || alt {
			return []byte("\x1b\r")
		}
		return []byte("\r")
	case code == 27:
		return esc("\x1b")
	case code == '\t' && shift:
		return []byte("\x1b[Z")
	case code == '\t':
		return esc("\t")
	case code == 127 && (ctrl || alt):
		return []byte("\x1b\x7f")
	case code == 127:
		return []byte("\x7f")
	case code >= pad && code < pad+len(keypad):
		return []byte(keypad[code-pad])
	case code < ' ' || code >= 57344 && code <= 63743 || !utf8.ValidRune(rune(code)):
		return nil
	}
	if ctrl {
		if code > 127 && base != 0 {
			code = base
		}
		if c, ok := ctrlByte(code, shift); ok {
			return esc(string(c))
		}
	}
	if shift {
		switch {
		case shifted != 0:
			code = shifted
		case code >= 'a' && code <= 'z':
			code -= 'a' - 'A'
		}
	}
	return esc(string(rune(code)))
}

func ctrlByte(code int, shift bool) (rune, bool) {
	switch {
	case code >= 'a' && code <= 'z' || code >= 'A' && code <= 'Z' || code >= '[' && code <= ']':
		return rune(code & 0x1f), true
	case code == ' ' || code == '@' || code == '2':
		return 0, true
	case code == '_' || code == '/' || code == '-' && shift:
		return 0x1f, true
	case code == '^' || code == '6' && shift:
		return 0x1e, true
	}
	return 0, false
}

// terminalSetup is /terminal-setup.
func (m *model) terminalSetup() {
	home, err := os.UserHomeDir()
	if err != nil {
		m.sessionReply("/terminal-setup", m.errText(err, "/terminal-setup"), true)
		return
	}
	text, ok := termsetup.Run(termsetup.Env{Get: os.Getenv, GOOS: runtime.GOOS, Home: home})
	m.sessionReply("/terminal-setup", termtext.Printable(text), !ok)
}
