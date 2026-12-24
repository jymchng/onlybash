package termtext

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// invisible is the one table of what a terminal draws as nothing, so that
// text can hide in it: control characters, and the characters that Unicode
// says to ignore when they cannot be drawn (tags, bidirectional controls,
// zero-width spaces and joiners, variation selectors, fillers).
//
// Visible drops them. Printable writes them out, and it also writes out what
// is no secret in a prompt but would spoil one line: line breaks, tabs, line
// separators and characters without a glyph.
func invisible(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case unicode.Is(unicode.Cc, r):
		return true
	case r < 0xad, // the usual case: nothing below is ignorable
		unicode.Is(unicode.Prepended_Concatenation_Mark, r), // Arabic number signs are drawn
		r >= 0xfff9 && r <= 0xfffb,                          // so are annotation marks
		r >= 0x13430 && r <= 0x1345f:                        // and hieroglyph joiners shape what is
		return false
	}
	return unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// flags are the only emoji spelled with tag characters.
var flags = []string{ // England, Scotland, Wales
	"🏴\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f",
	"🏴\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f",
	"🏴\U000e0067\U000e0062\U000e0077\U000e006c\U000e0073\U000e007f",
}

// next measures the character (or flag) at the start of s, and reports
// whether it is hidden: invisible, and not needed to write the text. prev is
// the last character before it that was not hidden, or 0.
func next(s string, prev rune) (r rune, size int, hidden bool) {
	r, size = utf8.DecodeRuneInString(s)
	if r == '🏴' {
		for _, f := range flags {
			if strings.HasPrefix(s, f) {
				return r, len(f), false
			}
		}
	}
	return r, size, invisible(r) && !joins(r, prev, s) && !selects(r, prev)
}

// joins reports whether r is a joiner between two characters that are not
// ASCII, as emoji and some scripts need, or one that shapes the end of an
// Indic word. rest starts with r.
func joins(r, prev rune, rest string) bool {
	if r != '\u200c' && r != '\u200d' || prev < 0x80 {
		return false
	}
	if prev >= 0x900 && prev <= 0xdff && unicode.Is(unicode.M, prev) {
		return true
	}
	next, _ := utf8.DecodeRuneInString(rest[utf8.RuneLen(r):])
	return next >= 0x80 && unicode.IsGraphic(next) && !invisible(next)
}

// selects reports whether r picks the form of the character before it: an
// emoji or keycap, a Chinese character or a Mongolian letter. One selector
// belongs to a character; more would be a hiding place.
func selects(r, prev rune) bool {
	switch {
	case r == '\ufe0e' || r == '\ufe0f':
		return unicode.In(prev, unicode.So, unicode.Sm, unicode.Sk, unicode.Po, unicode.Pd) && prev >= 0x80 ||
			prev >= '0' && prev <= '9' || prev == '#' || prev == '*' ||
			unicode.In(prev, unicode.L, unicode.No) && prev >= 0x2100 && prev <= 0x33ff // ℹ, Ⓜ, ㊗
	case r >= 0xfe00 && r <= 0xfe02, r >= 0xe0100 && r <= 0xe01ef:
		return unicode.Is(unicode.Han, prev)
	case r >= 0x180b && r <= 0x180f:
		return unicode.Is(unicode.Mongolian, prev) && !invisible(prev)
	}
	return false
}

// Visible returns s without its invisible characters, and how many they
// were. Bytes that are not UTF-8 stay as they are.
func Visible(s string) (string, int) {
	if !strings.ContainsFunc(s, invisible) {
		return s, 0
	}
	var b strings.Builder
	prev, removed := rune(0), 0
	for len(s) > 0 {
		r, size, hidden := next(s, prev)
		if hidden {
			removed++
		} else {
			b.WriteString(s[:size])
			prev = r
		}
		s = s[size:]
	}
	return b.String(), removed
}
