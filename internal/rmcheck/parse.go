package rmcheck

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
)

// A small reader for POSIX shell, enough to find the commands in a line and
// the words of each. It runs nothing. What it cannot read it says so.

const (
	lit  = iota // text
	vari        // a variable, or anything else whose value is not known
	sub         // the output of a command
	dir         // the folder the command runs in, as pwd prints it
)

// piece is a part of a word.
type piece struct {
	kind   int
	text   string // lit: the text; vari: the name; sub: the command
	quoted bool
	// guarded: an empty value stops the command, or cannot be: ${X:?}.
	guarded bool
	// or is what ${X:-or} gives when X has no value.
	or []piece
}

type word struct {
	pieces []piece
	raw    string
}

// literal is the word's text when nothing in it depends on the run.
//
//go:noinline
func (w word) literal() (string, bool) {
	var b calls.Builder
	for _, p := range w.pieces {
		if p.kind != lit {
			return "", false
		}
		b.WriteString(p.text)
	}
	return b.String(), true
}

type heredoc struct {
	end           string
	quoted, strip bool
	body          string
}

// command is one simple command; sep is what ended it.
type command struct {
	words []word
	subs  []string // commands inside it: $(…), `…`, <(…)
	docs  []*heredoc
	sep   string
}

type lexer struct {
	s    string
	i    int
	cur  command
	bad  bool       // could not be read to the end
	docs []*heredoc // bodies start after the next newline
	emit func(command)
}

func (l *lexer) at(k int) byte {
	if l.i+k < len(l.s) {
		return l.s[l.i+k]
	}
	return 0
}

func (l *lexer) end(sep string) {
	l.cur.sep = sep
	if len(l.cur.words)+len(l.cur.subs) > 0 || sep == "(" || sep == ")" {
		l.emit(l.cur)
	}
	l.cur = command{}
}

func (l *lexer) run() {
	for l.i < len(l.s) && !l.bad {
		c := l.s[l.i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			l.i++
		case c == '\\' && l.at(1) == '\n':
			l.i += 2
		case c == '\n':
			l.i++
			l.bodies() // before end: the command may read one
			l.end("\n")
		case c == '#':
			for l.i < len(l.s) && l.s[l.i] != '\n' {
				l.i++
			}
		case c == '&' && l.at(1) == '>':
			l.i++
			l.redirect()
		case c == '&' && l.at(1) == '&', c == '|' && l.at(1) == '|':
			l.i += 2
			l.end(string([]byte{c, c}))
		case c == ';' || c == '&' || c == '|' || c == '(' || c == ')':
			l.i++
			l.end(string(c))
		case (c == '<' || c == '>') && l.at(1) != '(':
			l.redirect()
		default:
			l.word()
		}
	}
	l.end("")
	if len(l.docs) > 0 {
		l.bad = true // a here-document without its text
	}
}

// word reads a word of the command, or the elements of NAME=(…).
func (l *lexer) word() {
	w := l.read()
	l.cur.words = append(l.cur.words, w)
	if l.at(0) != '(' || !strings.HasSuffix(w.raw, "=") {
		return
	}
	l.i++
	for l.i < len(l.s) && !l.bad {
		switch c := l.s[l.i]; {
		case c == ')':
			l.i++
			return
		case strings.IndexByte(" \t\r\n", c) >= 0:
			l.i++
		case strings.IndexByte(";&|(<>", c) >= 0:
			l.bad = true
		default:
			e := l.read()
			e.pieces = append(slices.Clone(w.pieces), e.pieces...)
			e.raw = w.raw + e.raw
			l.cur.words = append(l.cur.words, e)
		}
	}
	l.bad = true
}

func (l *lexer) redirect() {
	// The 2 of 2>file is not an argument.
	if n := len(l.cur.words); n > 0 && l.i > 0 && l.s[l.i-1] >= '0' && l.s[l.i-1] <= '9' {
		if strings.Trim(l.cur.words[n-1].raw, "0123456789") == "" {
			l.cur.words = l.cur.words[:n-1]
		}
	}
	op := l.i
	for l.i < len(l.s) && strings.IndexByte("<>&|", l.s[l.i]) >= 0 {
		l.i++
	}
	kind := l.s[op:l.i]
	strip := kind == "<<" && l.at(0) == '-'
	if strip {
		l.i++
	}
	for l.at(0) == ' ' || l.at(0) == '\t' {
		l.i++
	}
	w := l.read() // a file, not an argument
	if kind == "<<" {
		end, ok := w.literal()
		if !ok || end == "" {
			l.bad = true
			return
		}
		d := &heredoc{end: end, quoted: strings.ContainsAny(w.raw, `'"\`), strip: strip}
		l.docs, l.cur.docs = append(l.docs, d), append(l.cur.docs, d)
	}
}

// bodies reads the here-documents that start on this line.
func (l *lexer) bodies() {
	for _, d := range l.docs {
		found := false
		var body calls.Builder
		for l.i < len(l.s) && !found {
			line, _, _ := strings.Cut(l.s[l.i:], "\n")
			l.i = min(len(l.s), l.i+len(line)+1)
			if d.strip {
				line = strings.TrimLeft(line, "\t")
			}
			if found = line == d.end; !found {
				body.WriteString(line + "\n")
			}
		}
		if d.body = body.String(); !found {
			l.bad = true
		}
	}
	l.docs = nil
}

// read reads one word, up to a blank or an operator.
func (l *lexer) read() word {
	start := l.i
	var w word
	add := func(p piece) { w.pieces = append(w.pieces, p) }
	text := func(s string, quoted bool) {
		if n := len(w.pieces); n > 0 && w.pieces[n-1].kind == lit && w.pieces[n-1].quoted == quoted {
			w.pieces[n-1].text += s
			return
		}
		add(piece{text: s, quoted: quoted})
	}
	for l.i < len(l.s) && !l.bad {
		c := l.s[l.i]
		switch {
		case (c == '<' || c == '>') && l.at(1) == '(' && l.i == start:
			l.i += 2
			l.cur.subs = append(l.cur.subs, l.until(')'))
			text("/dev/fd/63", true)
		case strings.IndexByte(" \t\r\n;&|()<>", c) >= 0:
			w.raw = l.s[start:l.i]
			return w
		case c == '\\':
			if l.i+1 >= len(l.s) {
				l.bad = true
				break
			}
			if l.at(1) != '\n' {
				text(l.s[l.i+1:l.i+2], true)
			}
			l.i += 2
		case c == '\'':
			n := strings.IndexByte(l.s[l.i+1:], '\'')
			if n < 0 {
				l.bad = true
				break
			}
			text(l.s[l.i+1:l.i+1+n], true)
			l.i += n + 2
		case c == '"':
			l.i++
			text("", true)
			l.quoted(text, add)
		case c == '$' || c == '`':
			l.dollar(false, text, add)
		default:
			text(l.plain(" \t\r\n;&|()<>\\'\"$`"), false)
		}
	}
	w.raw = l.s[start:min(l.i, len(l.s))]
	return w
}

// quoted reads the rest of a "…" string.
func (l *lexer) quoted(text func(string, bool), add func(piece)) {
	for l.i < len(l.s) && !l.bad {
		switch c := l.s[l.i]; c {
		case '"':
			l.i++
			return
		case '\\':
			n := l.at(1)
			switch {
			case n == '\n':
			case n != 0 && strings.IndexByte("$`\"\\", n) >= 0:
				text(string(n), true)
			default:
				text(`\`, true)
				l.i-- // the next character stands for itself
			}
			l.i += 2
		case '$', '`':
			l.dollar(true, text, add)
		default:
			text(l.plain("\"\\$`"), true)
		}
	}
	l.bad = true
}

// plain takes the text up to the next of stops, at least one character.
func (l *lexer) plain(stops string) string {
	start := l.i
	for l.i++; l.i < len(l.s) && strings.IndexByte(stops, l.s[l.i]) < 0; l.i++ {
	}
	return l.s[start:l.i]
}

func nameByte(c byte, first bool) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || !first && c >= '0' && c <= '9'
}

// dollar reads what $ or ` starts.
func (l *lexer) dollar(quoted bool, text func(string, bool), add func(piece)) {
	command := func(script string) {
		l.cur.subs = append(l.cur.subs, script)
		add(piece{kind: sub, text: script, quoted: quoted})
	}
	if l.s[l.i] == '`' {
		var b calls.Builder
		for l.i++; l.i < len(l.s); l.i++ {
			c := l.s[l.i]
			if c == '`' {
				l.i++
				command(b.String())
				return
			}
			if c == '\\' && l.at(1) != 0 && strings.IndexByte("$`\\", l.at(1)) >= 0 {
				l.i++
				c = l.s[l.i]
			}
			b.WriteByte(c)
		}
		l.bad = true
		return
	}
	l.i++
	c := l.at(0)
	switch {
	case c == '(':
		l.i++
		in := l.until(')')
		if strings.HasPrefix(in, "(") && strings.HasSuffix(in, ")") {
			text("0", true) // $((arithmetic))
			return
		}
		command(in)
	case c == '{':
		l.i++
		l.braces(l.until('}'), quoted, text, add)
	case c == '\'' && !quoted:
		l.ansi(text)
	case c == '"' && !quoted:
		// $"…" is "…", which the caller reads next
	case nameByte(c, true):
		start := l.i
		for l.i < len(l.s) && nameByte(l.s[l.i], false) {
			l.i++
		}
		add(piece{kind: vari, text: l.s[start:l.i], quoted: quoted})
	case c == '@' || c == '*' || c >= '1' && c <= '9':
		l.i++
		add(piece{kind: vari, text: string(c), quoted: quoted})
	case c == '#' || c == '?' || c == '$' || c == '!' || c == '-' || c == '0':
		l.i++
		text("0", true) // never empty
	default:
		text("$", true)
	}
}

// braces reads the inside of ${…}.
func (l *lexer) braces(in string, quoted bool, text func(string, bool), add func(piece)) {
	if len(in) > 1 && in[0] == '#' {
		text("0", true) // a length
		return
	}
	n := 0
	for n < len(in) && (nameByte(in[n], false) || n == 0 && (in[n] == '@' || in[n] == '*')) {
		n++
	}
	name, op := in[:n], in[n:]
	// What follows the operator may run commands too.
	arg := strings.TrimPrefix(op, ":")
	if arg != "" {
		arg = arg[1:]
	}
	inner := &lexer{s: arg, emit: func(command) {}}
	var or []piece
	itext := func(s string, q bool) { or = append(or, piece{text: s, quoted: q}) }
	for inner.i < len(inner.s) && !inner.bad {
		if strings.IndexByte(" \t\r\n;&|()<>", inner.s[inner.i]) >= 0 {
			itext(inner.s[inner.i:inner.i+1], true)
			inner.i++
			continue
		}
		or = append(or, inner.read().pieces...)
	}
	l.cur.subs = append(l.cur.subs, inner.cur.subs...)
	l.bad = l.bad || inner.bad
	p := piece{kind: vari, text: name, quoted: quoted}
	switch {
	case op == "":
	case strings.HasPrefix(op, ":?"):
		p.guarded = true
	case strings.HasPrefix(strings.TrimPrefix(op, ":"), "-"), strings.HasPrefix(strings.TrimPrefix(op, ":"), "="):
		p.or = or
	default:
		p.text = "" // changed on the way: not known
	}
	add(p)
}

// ansi reads $'…'.
func (l *lexer) ansi(text func(string, bool)) {
	var b calls.Builder
	for l.i++; l.i < len(l.s); l.i++ {
		c := l.s[l.i]
		if c == '\'' {
			l.i++
			text(b.String(), true)
			return
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		l.i++
		switch n := l.at(0); n {
		case '\\', '\'', '"', '?':
			b.WriteByte(n)
		case 'n', 't', 'r':
			b.WriteByte(' ')
		default:
			l.bad = true // \x2f and the like could spell any path
			return
		}
	}
	l.bad = true
}

// until reads to the closing c, over quotes and what is nested.
func (l *lexer) until(c byte) string {
	start := l.i
	open := byte('(')
	if c == '}' {
		open = '{'
	}
	depth := 0
	for l.i < len(l.s) {
		switch b := l.s[l.i]; {
		case b == '\\':
			l.i++
		case b == '\'' && c == ')':
			n := strings.IndexByte(l.s[l.i+1:], '\'')
			if n < 0 {
				l.i = len(l.s)
				break
			}
			l.i += n + 1
		case b == '"' && c == ')':
			in := &lexer{s: l.s, i: l.i + 1}
			in.quoted(func(string, bool) {}, func(piece) {})
			if in.bad {
				l.i = len(l.s)
				break
			}
			l.i = in.i - 1
		case b == open:
			depth++
		case b == c && depth == 0:
			l.i++
			return l.s[start : l.i-1]
		case b == c:
			depth--
		}
		l.i++
	}
	l.i, l.bad = len(l.s), true
	return ""
}
