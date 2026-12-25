// Package script runs workflow scripts (PRD-081): a JavaScript file in Claude
// Code's format that starts agents and works with what they answer.
//
// The script runs in a process of its own (package engine), which this package
// starts, limits and ends. The two talk in lines of JSON over the process's
// input and output; what comes from there is treated as if a stranger had
// written it. This package has no JavaScript in it.
package script

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/errs"
)

// MaxScript is how long a script may be, in bytes.
const MaxScript = 1 << 20

// Meta is what a script says about itself.
type Meta struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Phases      []Phase `json:"phases,omitempty"`
}

// Phase is a group of agents in the progress view.
type Phase struct {
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

const (
	maxName   = 64
	maxText   = 2000
	maxPhases = 100
	maxNested = 32
)

// ReadMeta reads the `export const meta = {…}` that a script begins with. It
// only reads literal values, so nothing of the script has to run for it.
func ReadMeta(src string) (Meta, error) {
	m, _, err := readMeta(src)
	return m, err
}

// Body is the script as a program that a JavaScript engine can run: a function
// around it, so that it can await and return, and no export. Its lines keep
// their numbers.
func Body(src string) (string, error) {
	_, export, err := readMeta(src)
	if err != nil {
		return "", err
	}
	return "(async()=>{" + src[:export] + src[export+len("export"):] + "\n})()", nil
}

// readMeta also says where the word export stands.
func readMeta(src string) (m Meta, export int, err error) {
	if len(src) > MaxScript {
		return m, export, errs.Errorf("the script is longer than %d bytes", MaxScript)
	}
	p := &literals{src: src}
	p.space()
	export = p.pos
	for _, word := range []string{"export", "const", "meta", "="} {
		if !p.word(word) {
			return m, export, p.fail("a workflow script begins with `export const meta = { name: '…', description: '…' }`")
		}
	}
	v, err := p.value(0)
	if err != nil {
		return m, export, err
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return m, export, p.fail("meta must be an object")
	}
	if m.Name, err = text(obj, "name", maxName); err != nil {
		return m, export, err
	}
	if m.Description, err = text(obj, "description", maxText); err != nil {
		return m, export, err
	}
	if m.Name == "" || m.Description == "" {
		return m, export, errs.Errorf("meta needs a name and a description")
	}
	if !validName(m.Name) {
		return m, export, errs.Errorf("the name %q in meta: use letters, digits, '-', '_' and '.'", m.Name)
	}
	list, ok := obj["phases"].([]any)
	if !ok && obj["phases"] != nil {
		return m, export, errs.Errorf("phases in meta must be a list")
	}
	if len(list) > maxPhases {
		return m, export, errs.Errorf("meta lists more than %d phases", maxPhases)
	}
	for _, e := range list {
		ph := Phase{}
		switch e := e.(type) {
		case string:
			ph.Title = e
		case map[string]any:
			if ph.Title, err = text(e, "title", maxText); err != nil {
				return m, export, err
			}
			ph.Detail, _ = e["detail"].(string)
		}
		if ph.Title == "" {
			return m, export, errs.Errorf("each phase in meta needs a title")
		}
		m.Phases = append(m.Phases, ph)
	}
	return m, export, nil
}

func text(obj map[string]any, key string, limit int) (string, error) {
	s, ok := obj[key].(string)
	if !ok && obj[key] != nil {
		return "", errs.Errorf("%s in meta must be a text", key)
	}
	if len(s) > limit {
		return "", errs.Errorf("%s in meta is longer than %d bytes", key, limit)
	}
	return s, nil
}

// validName: it becomes a command and a file name.
func validName(s string) bool {
	for i, r := range s {
		if !(r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) || i > 0 && strings.ContainsRune("-_.", r)) {
			return false
		}
	}
	return s != ""
}

// literals reads JavaScript literals: texts, numbers, true, false, null, lists
// and objects of these.
type literals struct {
	src string
	pos int
}

func (p *literals) fail(format string, args ...any) error {
	return errs.Errorf("line %d: %s", 1+strings.Count(p.src[:min(p.pos, len(p.src))], "\n"), fmt.Sprintf(format, args...))
}

// space skips blanks and comments.
func (p *literals) space() {
	for p.pos < len(p.src) {
		rest := p.src[p.pos:]
		r, n := utf8.DecodeRuneInString(rest)
		switch {
		case unicode.IsSpace(r) || r == '\ufeff':
			p.pos += n
		case strings.HasPrefix(rest, "//"):
			if i := strings.IndexByte(rest, '\n'); i >= 0 {
				p.pos += i
			} else {
				p.pos = len(p.src)
			}
		case strings.HasPrefix(rest, "/*"):
			i := strings.Index(rest[2:], "*/")
			if i < 0 {
				p.pos = len(p.src)
				return
			}
			p.pos += i + 4
		default:
			return
		}
	}
}

func (p *literals) word(w string) bool {
	p.space()
	if !strings.HasPrefix(p.src[p.pos:], w) {
		return false
	}
	if next, _ := utf8.DecodeRuneInString(p.src[p.pos+len(w):]); w != "=" && inWord(next) {
		return false
	}
	p.pos += len(w)
	return true
}

func inWord(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) && r != utf8.RuneError
}

func (p *literals) next(c byte) bool {
	p.space()
	if p.pos < len(p.src) && p.src[p.pos] == c {
		p.pos++
		return true
	}
	return false
}

func (p *literals) value(depth int) (any, error) {
	if depth > maxNested {
		return nil, p.fail("meta is nested too deeply")
	}
	p.space()
	if p.pos >= len(p.src) {
		return nil, p.fail("meta does not end")
	}
	switch c := p.src[p.pos]; {
	case c == '{':
		return p.object(depth)
	case c == '[':
		p.pos++
		list := []any{}
		for !p.next(']') {
			v, err := p.value(depth + 1)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
			if !p.next(',') {
				if !p.next(']') {
					return nil, p.fail("a ',' or ']' is missing in meta")
				}
				break
			}
		}
		return list, nil
	case c == '\'' || c == '"' || c == '`':
		return p.quoted()
	case c == '-' || c == '.' || c >= '0' && c <= '9':
		start := p.pos
		for p.pos < len(p.src) && strings.IndexByte("+-._0123456789abcdefABCDEFxXoO", p.src[p.pos]) >= 0 {
			p.pos++
		}
		digits := strings.ReplaceAll(p.src[start:p.pos], "_", "")
		n, err := strconv.ParseFloat(digits, 64)
		if whole, werr := strconv.ParseInt(digits, 0, 64); err != nil && werr == nil { // 0x10
			n, err = float64(whole), nil
		}
		if err != nil {
			return nil, p.fail("%q in meta is not a number", p.src[start:p.pos])
		}
		return n, nil
	}
	for w, v := range map[string]any{"true": true, "false": false, "null": nil, "undefined": nil} {
		if p.word(w) {
			return v, nil
		}
	}
	return nil, p.fail("meta may only hold plain values, no variables, calls or spreads")
}

func (p *literals) object(depth int) (any, error) {
	p.pos++
	obj := map[string]any{}
	for !p.next('}') {
		if p.pos >= len(p.src) {
			return nil, p.fail("meta does not end")
		}
		var key string
		if c := p.src[p.pos]; c == '\'' || c == '"' {
			s, err := p.quoted()
			if err != nil {
				return nil, err
			}
			key = s
		} else {
			start := p.pos
			for p.pos < len(p.src) {
				r, n := utf8.DecodeRuneInString(p.src[p.pos:])
				if !inWord(r) {
					break
				}
				p.pos += n
			}
			key = p.src[start:p.pos]
		}
		if key == "" || !p.next(':') {
			return nil, p.fail("meta may only hold `name: value` pairs with plain values")
		}
		v, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		obj[key] = v
		if !p.next(',') {
			if !p.next('}') {
				return nil, p.fail("a ',' or '}' is missing in meta")
			}
			break
		}
	}
	return obj, nil
}

func (p *literals) quoted() (string, error) {
	quote := p.src[p.pos]
	p.pos++
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case c == quote:
			p.pos++
			return b.String(), nil
		case c == '\n' && quote != '`':
			return "", p.fail("a text in meta does not end")
		case c == '$' && quote == '`' && strings.HasPrefix(p.src[p.pos:], "${"):
			return "", p.fail("meta may only hold plain values, no ${…}")
		case c != '\\':
			b.WriteByte(c)
			p.pos++
		default:
			if err := p.escape(&b); err != nil {
				return "", err
			}
		}
	}
	return "", p.fail("a text in meta does not end")
}

func (p *literals) escape(b *strings.Builder) error {
	p.pos++
	if p.pos >= len(p.src) {
		return p.fail("a text in meta does not end")
	}
	c := p.src[p.pos]
	p.pos++
	if i := strings.IndexByte("nrtbfv0", c); i >= 0 {
		b.WriteByte("\n\r\t\b\f\v\x00"[i])
		return nil
	}
	digits := map[byte]int{'x': 2, 'u': 4}[c]
	switch {
	case c == '\n': // the line goes on
	case digits == 0:
		p.pos--
		r, n := utf8.DecodeRuneInString(p.src[p.pos:])
		b.WriteRune(r)
		p.pos += n
	default:
		r, ok := p.hex(digits)
		if ok && r >= 0xd800 && r < 0xdc00 && strings.HasPrefix(p.src[p.pos:], `\u`) {
			p.pos += 2
			var low rune
			low, ok = p.hex(4)
			r = (r-0xd800)<<10 + (low - 0xdc00) + 0x10000
		}
		if !ok {
			return p.fail("a wrong \\%c in meta", c)
		}
		b.WriteRune(r)
	}
	return nil
}

func (p *literals) hex(n int) (rune, bool) {
	rest := p.src[p.pos:]
	if n == 4 && strings.HasPrefix(rest, "{") {
		end := strings.IndexByte(rest, '}')
		if end < 0 {
			return 0, false
		}
		v, err := strconv.ParseUint(rest[1:end], 16, 32)
		p.pos += end + 1
		return rune(v), err == nil && v <= unicode.MaxRune
	}
	if len(rest) < n {
		return 0, false
	}
	v, err := strconv.ParseUint(rest[:n], 16, 32)
	p.pos += n
	return rune(v), err == nil
}
