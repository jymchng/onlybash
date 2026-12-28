package tui

// The colours of code, in answers and in /diff: comments, strings, numbers and
// keywords, by a table of the languages met most. mdInline.token reads a line
// from left to right and looks back at most one character, so what is drawn
// does not change when more of the line arrives (markdown.go). A wrong guess
// gives a wrong colour, never another character.

import (
	"path"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/termtext"
)

// codeOff is the setting syntaxHighlightingDisabled.
var codeOff atomic.Bool

func syntaxOff(o *Options) bool {
	off := o.screen().SyntaxHighlightingDisabled
	return off != nil && *off
}

// codeLang is a language. Its lists have a space around each word.
type codeLang struct {
	_      [0]func()
	names  string // of the language, and the ends of its files' names
	words  string // its keywords
	line   string // starts a comment up to the end of the line; # only after a space
	quotes string // start and end a string
	multi  uint8  // how many of quotes, from the end, go on over lines
	raw    uint8  // and in how many a backslash is nothing special
	kind   byte
}

// What is particular about a language.
const (
	codeC       = 'c' // has /* comments */
	codeAnyCase = 'a' // too, and a keyword may be in capitals
	codeKeys    = 'k' // `name: `
	codeStyle   = 's' // both
	codeTags    = 't'
	codeTriple  = '3' // """ and '''
	codeRust    = 'r' // has /* comments */; 'a is a lifetime, 'a' a character
)

// What a token ends inside of, for the next one and the next line. A quote
// stands for a string that ends with it.
const (
	inComment = '*'
	inLine    = '#'
	inMarkup  = '!' // <!--
	inTag     = '<'
	inTriple  = 0x80 // and the quote
)

var codeLangs = [...]codeLang{
	{names: " go golang ", line: "//", quotes: "\"'`", multi: 1, raw: 1, kind: codeC,
		words: " break case chan const continue default defer else fallthrough false for func go goto if import interface iota map nil package range return select struct switch true type var "},
	{names: " py python python3 pyw pyi ", line: "#", quotes: "\"'", kind: codeTriple,
		words: " and as assert async await break case class continue def del elif else except False finally for from global if import in is lambda match None not or pass raise return self True try while with yield "},
	{names: " js javascript jsx mjs cjs ts typescript tsx mts cts ", line: "//", quotes: "\"'`", multi: 1, kind: codeC,
		words: " any as async await boolean break case catch class const continue default delete do else enum export extends false finally for from function get if implements import in instanceof interface let never new null number of private public readonly return set static string super switch this throw true try type typeof undefined var void while yield "},
	{names: " json jsonc json5 jsonl ", line: "//", quotes: "\"", kind: codeC, words: " true false null "},
	{names: " yaml yml ", line: "#", quotes: "\"'", raw: 1, kind: codeKeys, words: " true false null yes no "},
	{names: " sh bash shell zsh ", line: "#", quotes: "\"'", multi: 2, raw: 1,
		words: " break case continue do done elif else esac exit export fi for function if in local return select set shift then trap unset until while "},
	{names: " rs rust ", line: "//", quotes: "'\"", multi: 1, kind: codeRust,
		words: " as async await bool break const continue crate dyn else enum extern false fn for i32 i64 if impl in let loop match mod move mut pub ref return self Self static str struct super trait true type u8 u32 u64 unsafe use usize where while "},
	{names: " c h cpp c++ cc cxx hpp hh java cs csharp c# kt kotlin swift scala dart ", line: "//", quotes: "\"'", kind: codeC,
		words: " abstract auto bool boolean break byte case catch char class const continue default delete do double else enum extends false final finally float for fun func if implements import in inline int interface let long namespace new nil null nullptr override package private protected public return short static string struct super switch template this throw throws true try typedef using val var virtual void when while "},
	{names: " sql mysql postgresql postgres psql sqlite ", line: "--", quotes: "\"'", multi: 1, raw: 2, kind: codeAnyCase,
		words: " all alter and as asc between by case create default delete desc distinct drop else end exists from full group having if in index inner insert into is join key left like limit not null offset on or order primary references right select set table then union unique update values view when where with "},
	{names: " html htm xml svg xhtml vue ", quotes: "\"'", multi: 2, raw: 2, kind: codeTags},
	{names: " css scss less ", quotes: "\"'", kind: codeStyle},
}

// codeDiff stands for a block of changes among the languages.
const codeDiff = 255

// codeLangOf is the place of a language in codeLangs, from 1, 0 for one that
// is not there. info is what stands behind the ``` of a code block.
func codeLangOf(info string) uint8 {
	info = strings.TrimLeft(info, " \t{.")
	if i := strings.IndexAny(info, " \t,:;{}"); i >= 0 {
		info = info[:i]
	}
	if codeOff.Load() {
		return 0
	}
	info = strings.ToLower(info)
	if info == "diff" || info == "patch" {
		return codeDiff
	}
	info = " " + info + " "
	for i := range codeLangs {
		if strings.Contains(codeLangs[i].names, info) {
			return uint8(i + 1)
		}
	}
	return 0
}

// codeWord reports a character of a word. keys: "-" is one too.
//
//go:noinline
func codeWord(c byte, keys bool) bool {
	return mdAlnum(c) || c == '_' || c >= 0x80 || keys && c == '-'
}

// lastOf reports that q is one of the last n of quotes.
//
//go:noinline
func lastOf(quotes string, n uint8, q byte) bool {
	return mdIn(quotes[len(quotes)-int(n):], q)
}

// begins reports that the rest of the line starts with mark. While the line
// grows, a mark that is half there leaves it open.
//
//go:noinline
func (p *mdInline) begins(i int, mark string) bool {
	rest := p.s[i:]
	p.unsure = p.unsure || p.open && len(rest) < len(mark) && strings.HasPrefix(mark, rest)
	return strings.HasPrefix(rest, mark)
}

// token finds what starts at i: p.pen is its colour, p.until its end and p.in
// what is inside from there on.
func (p *mdInline) token(i int) {
	s, open := p.s, false // a string or comment that goes on
	keys := mdIn("ks", codeLangs[p.lang-1].kind)
	j := i + 1
	switch {
	case p.in != 0 && p.in != inTag:
		j = p.inside(i)
		open = p.in != 0 && p.in != inTag
	case i > 0 && codeWord(s[i], keys) && codeWord(s[i-1], keys): // the rest of a word has its colour
		for j < len(s) && codeWord(s[j], keys) {
			j++
		}
	default:
		j = p.start(i, keys)
	}
	// What combines with the last character stays with it.
	for !open && j < len(s) && s[j] >= 0x80 {
		_, n := utf8.DecodeRuneInString(s[j:])
		if ansi.StringWidth(s[j:j+n]) > 0 {
			break
		}
		j += n
	}
	p.until = j
	if p.open && !open && j == len(s) && j-i <= 64 {
		p.unsure = true // more of it can still come
	}
}

// inside finds the end of a string or comment, or of a part of it.
func (p *mdInline) inside(i int) int {
	s, l, j := p.s, &codeLangs[p.lang-1], i
	end, escapes := "", false
	switch p.pen = mdDim; p.in {
	case inLine:
	case inComment:
		end = "*/"
	case inMarkup:
		end = "-->"
	default:
		p.pen = mdYellow
		q := p.in &^ inTriple
		end = `"""'''` + "`"
		end = end[strings.IndexByte(end, q):]
		if end = end[:1]; p.in != q {
			end = strings.Repeat(end, 3)
		}
		escapes = !lastOf(l.quotes, l.raw, q)
	}
	if escapes && p.until != i { // taken up again: is this character escaped?
		k := i
		for k > 0 && s[k-1] == '\\' {
			k--
		}
		j += (i - k) % 2
	}
	for ; j < len(s); j++ {
		switch c := s[j]; {
		case escapes && c == '\\':
			j++
		case end != "" && strings.HasPrefix(s[j:], end):
			if p.in = 0; l.kind == codeTags && end != "-->" {
				p.in = inTag
			}
			return j + len(end)
		case j-i >= 512 && (c < 0x80 || c >= 0xe4 && c <= 0xe9):
			return j
		}
	}
	if len(end) > 1 && strings.HasSuffix(s, end[:1]) {
		p.unsure = p.unsure || p.open // the end may be half there
	}
	return len(s)
}

// start is token outside of strings and comments. It returns the end.
func (p *mdInline) start(i int, keys bool) int {
	s, l := p.s, &codeLangs[p.lang-1]
	c, before := s[i], byte(' ')
	if i > 0 {
		before = s[i-1]
	}
	tags := l.kind == codeTags
	p.pen = mdDim
	switch {
	case l.line != "" && (c != '#' || before <= ' ') && p.begins(i, l.line):
		p.in = inLine
		return i + len(l.line)
	case mdIn("cars", l.kind) && p.begins(i, "/*"):
		p.in = inComment
		return i + 2
	case tags && p.begins(i, "<!--"):
		p.in = inMarkup
		return i + 4
	}
	p.pen = 0
	j := i + 1
	switch {
	case mdIn(l.quotes, c):
		if tags && p.in != inTag || l.kind == codeKeys && codeWord(before, true) {
			break
		}
		if l.kind == codeRust && c == '\'' && !p.character(i) {
			break
		}
		p.pen, p.in = mdYellow, c
		if l.kind == codeTriple && p.begins(i, strings.Repeat(s[i:j], 3)) {
			p.in |= inTriple
			j += 2
		}
		return j
	case codeWord(c, keys):
		for j < len(s) && codeWord(s[j], keys) {
			j++
		}
		n := j - i
		switch first := strings.TrimLeft(s[i:j], "-"); {
		case tags:
			if p.in == inTag && (before == '<' || before == '/') {
				p.pen = mdURL
			}
		case first != "" && first[0] >= '0' && first[0] <= '9':
			p.pen = mdCode
		case keys && n <= 64 && j < len(s) && s[j] == ':' && (j+1 < len(s) && s[j+1] <= ' ' || j+1 == len(s)):
			p.pen = mdURL
			p.unsure = p.unsure || p.open && j+1 == len(s)
		case n <= 16:
			word := s[i:j]
			if l.kind == codeAnyCase {
				word = strings.ToLower(word)
			}
			if strings.Contains(l.words, " "+word+" ") {
				p.pen = mdURL
			}
		}
		return j
	case c == '.' && before >= '0' && before <= '9' && !tags:
		if p.unsure = p.unsure || p.open && j == len(s); j < len(s) && s[j] >= '0' && s[j] <= '9' {
			p.pen = mdCode
		}
		return j
	case tags && c == '<':
		if p.unsure = p.unsure || p.open && j == len(s); j < len(s) && (mdAlnum(s[j]) || mdIn("/!?", s[j])) {
			p.in = inTag
		}
		return j
	case tags && c == '>':
		p.in = 0
	}
	for j < len(s) && (s[j] <= ' ' || mdIn("(){}[];,=+", s[j])) {
		j++
	}
	return j
}

// character reports a character in quotes at i, as Rust writes it.
func (p *mdInline) character(i int) bool {
	rest := p.s[i+1:]
	_, n := utf8.DecodeRuneInString(rest)
	p.unsure = p.unsure || p.open && len(rest) <= n
	return strings.HasPrefix(rest, "\\") || len(rest) > n && rest[n] == '\''
}

// ends is what the next line starts inside of.
func (p *mdInline) ends() byte {
	if q := p.in; p.lang == 0 || q == inLine || (q == '"' || q == '\'' || q == '`') && !lastOf(codeLangs[p.lang-1].quotes, codeLangs[p.lang-1].multi, q) {
		return 0
	}
	return p.in
}

// diffPen is the colour of a line of a patch.
//
//go:noinline
func diffPen(line string) mdAttr {
	if line != "" {
		switch line[0] {
		case '+':
			return mdGreen
		case '-':
			return mdRed
		case '@', '\\':
			return mdDim
		}
	}
	return 0
}

// diffCode is what the colours of a file's changes need.
type diffCode struct {
	lang   uint8
	starts []byte // what each line starts inside of
}

// scan finds what each line of the changes starts inside of, for diffLine:
// both sides by themselves, from the start of each hunk.
func (f *diffFile) scan() {
	f.code = nil
	lang := codeLangOf(path.Ext(f.path))
	if lang == 0 || lang == codeDiff || envvar.Falsy(envvar.SyntaxHighlight) {
		return
	}
	f.code = &diffCode{lang: lang, starts: make([]byte, len(f.lines))}
	var was, now byte
	for i, l := range f.lines {
		p := mdInline{s: l, lang: lang, in: now}
		if l == "" || l[0] == '\\' {
			continue
		} else if l[0] == '@' {
			was, now = 0, 0
			continue
		} else if l[0] == '-' {
			p.in = was
		}
		f.code.starts[i] = p.in
		same := was == now
		for at := 1; at < len(l); at = p.until {
			p.token(at)
		}
		if l[0] != '+' && (same || l[0] == '-') {
			was = p.ends()
		}
		if l[0] != '-' {
			now = p.ends()
		}
	}
}

// diffLine draws a line of a patch: the sign and what has no colour as code
// in that of the change.
func (m *model) diffLine(f *diffFile, i int) string {
	l := f.lines[i]
	if len(l) > mdLine { // more than a window holds
		l = strings.ToValidUTF8(l[:mdLine], "")
	}
	l = termtext.Printable(strings.ReplaceAll(strings.TrimSuffix(l, "\r"), "\t", "    "))
	var (
		p    = mdInline{s: l, raw: true, attr: diffPen(l)}
		pens = pensOf(m.styles)
		row  mdRow
		t    mdToken
	)
	if f.code != nil && l != "" && mdIn(" +-", l[0]) {
		p.at, p.lang, p.in = 1, f.code.lang, f.code.starts[i]
		if t.text, t.attr = l[:1], p.attr; t.attr != 0 {
			t.attr |= mdBold
		}
		row.write(pens, &t, 1)
	}
	for p.next(&t) {
		row.write(pens, &t, 1)
	}
	return m.styles.behindDiff(l, row.take(pens))
}
