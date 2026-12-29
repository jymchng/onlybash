package tui

import (
	"bytes"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
)

// Bubble Tea reads 256 bytes at a time and begins a paste anew with each of
// them until its end is there: 5 MB took minutes. From longPasteBytes on the
// text goes past it, and what it gets is a paste with the text's name.
const longPasteBytes = 16 << 10

const longPasteName = "\x00onlybash long paste "

type longPastes struct {
	reading []byte // the paste that is being read, from its beginning; nil: none
	mu      sync.Mutex
	last    int
	texts   map[int][]byte
}

// keep takes what was read, and returns what is for Bubble Tea.
func (l *longPastes) keep(b []byte) []byte {
	if l.reading == nil {
		i := bytes.LastIndex(b, []byte(pasteBegins))
		if i < 0 || bytes.Contains(b[i:], []byte(pasteEnds)) {
			return b
		}
		l.reading = append([]byte{}, b[i:]...)
		return b[:i]
	}
	from := max(0, len(l.reading)-len(pasteEnds))
	l.reading = append(l.reading, b...)
	end := bytes.Index(l.reading[from:], []byte(pasteEnds))
	if end < 0 {
		return nil
	}
	end += from
	paste, rest := l.reading[:end], l.reading[end+len(pasteEnds):]
	l.reading = nil
	var out []byte
	if len(paste) < longPasteBytes {
		out = append(paste[:end:end], pasteEnds...)
	} else {
		l.mu.Lock()
		l.last++
		if l.texts == nil {
			l.texts = map[int][]byte{}
		}
		l.texts[l.last] = paste[len(pasteBegins):]
		out = []byte(pasteBegins + longPasteName + strconv.Itoa(l.last) + pasteEnds)
		l.mu.Unlock()
	}
	return append(out, l.keep(rest)...)
}

// whole gives a paste its text back.
func (l *longPastes) whole(msg tea.Msg) tea.Msg {
	key, ok := msg.(tea.KeyMsg)
	if l == nil || !ok || !key.Paste || len(key.Runes) == 0 || key.Runes[0] != 0 {
		return msg
	}
	name, ok := strings.CutPrefix(string(key.Runes), longPasteName)
	id, err := strconv.Atoi(name)
	if !ok || err != nil {
		return msg
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	text, ok := l.texts[id]
	if !ok {
		return msg
	}
	delete(l.texts, id)
	key.Runes = make([]rune, 0, utf8.RuneCount(text))
	for len(text) > 0 {
		r, n := utf8.DecodeRune(text)
		if r != utf8.RuneError {
			key.Runes = append(key.Runes, r)
		}
		text = text[n:]
	}
	return key
}
