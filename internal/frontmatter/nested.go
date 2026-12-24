package frontmatter

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// maxNested is how deep a value of Nested may go.
const maxNested = 16

// Nested reads one field of a document's header whose value has a structure,
// and returns it as JSON, nil without the field. It knows YAML's indented and
// inline maps and lists, quoted and plain text, and block text. Anything else
// is an error: a hook that is read wrong is worse than one that is not read.
func Nested(doc, field string) (json.RawMessage, error) {
	doc = strings.ReplaceAll(strings.TrimPrefix(doc, "\ufeff"), "\r\n", "\n")
	head, ok := strings.CutPrefix(doc, "---\n")
	end := strings.Index(head, "\n---")
	if !ok || end < 0 {
		return nil, nil
	}
	r := nested{lines: strings.Split(head[:end], "\n")}
	from, to := -1, len(r.lines)
	for i, l := range r.lines {
		if l == "" || strings.ContainsRune(" \t#", rune(l[0])) || l == "-" || strings.HasPrefix(l, "- ") {
			continue
		}
		if from >= 0 && to == len(r.lines) {
			to = i
		}
		if k, _, isKey := cutKey(l); isKey && unquote(k) == field {
			if from >= 0 {
				return nil, errs.Errorf("%s is given twice", field)
			}
			from = i
		}
	}
	if from < 0 {
		return nil, nil
	}
	r.lines, r.first = r.lines[from:to], from+2 // the first line is ---
	v, err := r.mapping(0, 0)
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(v[field])
	return out, err
}

type nested struct {
	lines []string
	first int // the number of lines[0] in the file
	at    int
}

func (r *nested) bad(format string, args ...any) error {
	return errs.Errorf("line %d: "+format, append([]any{min(r.at, len(r.lines)-1) + r.first}, args...)...)
}

// peek is the next line that says something, without its indentation.
func (r *nested) peek() (indent int, text string, err error) {
	for ; r.at < len(r.lines); r.at++ {
		l := r.lines[r.at]
		if text = strings.TrimLeft(l, " "); strings.TrimSpace(text) == "" || text[0] == '#' {
			continue
		}
		if text[0] == '\t' {
			return 0, "", r.bad("a tab in the indentation")
		}
		return len(l) - len(text), text, nil
	}
	return -1, "", nil
}

func isItem(text string) bool { return text == "-" || strings.HasPrefix(text, "- ") }

// block reads the map or list whose lines begin at indent.
func (r *nested) block(indent, depth int) (any, error) {
	_, text, _ := r.peek()
	if depth > maxNested {
		return nil, r.bad("too deep")
	}
	if !isItem(text) {
		return r.mapping(indent, depth)
	}
	out := []any{}
	for {
		at, text, err := r.peek()
		if err != nil || at < indent || at == indent && !isItem(text) {
			return out, err
		}
		if at > indent {
			return nil, r.bad("wrong indentation")
		}
		rest := strings.TrimLeft(text[1:], " ")
		var v any
		if _, _, isMap := cutKey(rest); isMap || isItem(rest) {
			// "- key: value" begins a map, whose other keys stand below key.
			inner := at + len(text) - len(rest)
			r.lines[r.at] = strings.Repeat(" ", inner) + rest
			v, err = r.block(inner, depth+1)
		} else {
			r.at++
			v, err = r.value(rest, indent, indent+1, depth)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
}

func (r *nested) mapping(indent, depth int) (map[string]any, error) {
	out := map[string]any{}
	for {
		at, text, err := r.peek()
		if err != nil || at < indent || at == indent && isItem(text) {
			return out, err
		}
		if at > indent {
			return nil, r.bad("wrong indentation")
		}
		k, rest, ok := cutKey(text)
		if !ok {
			return nil, r.bad("%q is not \"name: value\"", text)
		}
		key := unquote(k)
		if _, twice := out[key]; twice {
			return nil, r.bad("%s is given twice", key)
		}
		r.at++
		if out[key], err = r.value(rest, indent, indent, depth); err != nil {
			return nil, err
		}
	}
}

// value reads what follows "key:" or "-" on a line: rest, or the lines below
// it, which begin after indent, or for a list at list.
func (r *nested) value(rest string, indent, list, depth int) (any, error) {
	if rest != "" && (rest[0] == '|' || rest[0] == '>') {
		return r.blockText(Clean(rest), indent)
	}
	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, "#") {
		rest = ""
	}
	at, text, err := r.peek()
	if err != nil {
		return nil, err
	}
	if rest == "" {
		if at > indent || at == list && at >= 0 && isItem(text) {
			return r.block(at, depth+1)
		}
		return nil, nil
	}
	for ; err == nil && at > indent; at, text, err = r.peek() { // it goes on below
		rest += "\n" + strings.TrimSpace(text)
		r.at++
	}
	if err != nil {
		return nil, err
	}
	r.at-- // for the line number of an error
	defer func() { r.at++ }()
	f := flow{s: Clean(rest)}
	if rest[0] == '[' || rest[0] == '{' {
		f.s = strings.ReplaceAll(rest, "\n", " ")
	}
	v, err := f.value(depth, "")
	if f.space(); err == nil && f.i < len(f.s) {
		err = errs.Errorf("cannot read %q", f.s[f.i:])
	}
	if err != nil {
		return nil, r.bad("%w", err)
	}
	return v, nil
}

func (r *nested) blockText(mark string, indent int) (any, error) {
	if strings.Trim(mark[1:], "+-") != "" || len(mark) > 2 {
		return nil, r.bad("cannot read %q", mark)
	}
	var lines []string
	inner := 0
	for ; r.at < len(r.lines); r.at++ {
		l := r.lines[r.at]
		n := len(l) - len(strings.TrimLeft(l, " "))
		if strings.TrimSpace(l) == "" {
			lines = append(lines, "")
			continue
		}
		if n <= indent {
			break
		}
		if inner == 0 {
			inner = n
		}
		if n < inner {
			return nil, r.bad("wrong indentation")
		}
		if mark[0] == '>' && n > inner {
			return nil, r.bad("an indented line in folded text")
		}
		lines = append(lines, l[inner:])
	}
	text := strings.Join(lines, "\n")
	body := strings.TrimRight(text, "\n")
	if mark[0] == '>' {
		var b strings.Builder
		for i, p := range strings.Split(body, "\n") {
			switch {
			case p == "":
				b.WriteByte('\n')
				continue
			case i > 0 && !strings.HasSuffix(b.String(), "\n"):
				b.WriteByte(' ')
			}
			b.WriteString(p)
		}
		body = b.String()
	}
	switch {
	case strings.HasSuffix(mark, "+"):
		return body + text[len(strings.TrimRight(text, "\n")):] + "\n", nil
	case strings.HasSuffix(mark, "-") || body == "":
		return body, nil
	}
	return body + "\n", nil
}

// cutKey divides "key: value". A key is a plain word or quoted.
func cutKey(text string) (key, rest string, ok bool) {
	if text == "" {
		return "", "", false
	}
	i := 0
	if q := text[0]; q == '"' || q == '\'' {
		end := strings.IndexByte(text[1:], q)
		if end < 0 {
			return "", "", false
		}
		i = end + 2
	} else if strings.IndexByte("[{&*!|>%@`", q) >= 0 {
		return "", "", false
	} else if i = strings.Index(text+" ", ": "); i < 0 {
		return "", "", false
	}
	rest, ok = strings.CutPrefix(text[i:], ":")
	if !ok || rest != "" && rest[0] != ' ' || strings.Contains(text[:i], " #") {
		return "", "", false
	}
	return text[:i], strings.TrimLeft(rest, " "), true
}

// flow reads a value that stands on one line.
type flow struct {
	s string
	i int
}

func (f *flow) space() {
	for f.i < len(f.s) && f.s[f.i] == ' ' {
		f.i++
	}
}

// value reads up to one of the characters in end, "" for the whole text.
func (f *flow) value(depth int, end string) (any, error) {
	f.space()
	if depth > maxNested {
		return nil, errs.Errorf("too deep")
	}
	if f.i == len(f.s) || strings.IndexByte(end, f.s[f.i]) >= 0 {
		return nil, nil
	}
	switch c := f.s[f.i]; c {
	case '"', '\'':
		return f.quoted(c)
	case '[':
		f.i++
		out := []any{}
		for {
			if f.space(); f.take(']') {
				return out, nil
			}
			v, err := f.value(depth+1, ",]")
			if err != nil {
				return nil, err
			}
			out = append(out, v)
			if f.space(); !f.take(',') && (f.i == len(f.s) || f.s[f.i] != ']') {
				return nil, errs.Errorf("the list is not closed")
			}
		}
	case '{':
		f.i++
		out := map[string]any{}
		for {
			if f.space(); f.take('}') {
				return out, nil
			}
			k, err := f.value(depth+1, ":}")
			key, isText := k.(string)
			if err != nil || !isText || !f.take(':') {
				return nil, errs.Errorf("the {…} is not \"name: value\" pairs, or not closed")
			}
			if _, twice := out[key]; twice {
				return nil, errs.Errorf("%s is given twice", key)
			}
			if out[key], err = f.value(depth+1, ",}"); err != nil {
				return nil, err
			}
			if f.space(); !f.take(',') && (f.i == len(f.s) || f.s[f.i] != '}') {
				return nil, errs.Errorf("the {…} is not closed")
			}
		}
	case '&', '*', '!', '|', '>', '%', '@', '`', ']', '}', ',':
		return nil, errs.Errorf("text that begins with %c needs quotes", c)
	}
	from := f.i
	if end == "" {
		f.i = len(f.s)
	} else if n := strings.IndexAny(f.s[f.i:], end+"[]{},"); n < 0 {
		f.i = len(f.s)
	} else {
		f.i += n
	}
	text := strings.TrimSpace(f.s[from:f.i])
	if strings.Contains(text, ": ") || strings.HasSuffix(text, ":") || strings.Contains(text, " #") {
		return nil, errs.Errorf("%q needs quotes", text)
	}
	return plain(text), nil
}

func (f *flow) take(c byte) bool {
	if f.i < len(f.s) && f.s[f.i] == c {
		f.i++
		return true
	}
	return false
}

func (f *flow) quoted(q byte) (string, error) {
	var b strings.Builder
	for f.i++; f.i < len(f.s); f.i++ {
		c := f.s[f.i]
		switch {
		case c == q && q == '\'' && strings.HasPrefix(f.s[f.i+1:], "'"):
			f.i++
			b.WriteByte(c)
		case c == q:
			f.i++
			return b.String(), nil
		case c == '\\' && q == '"':
			f.i++
			n := 2
			if strings.HasPrefix(f.s[f.i:], "/") {
				b.WriteByte('/')
				continue
			}
			if strings.HasPrefix(f.s[f.i:], "x") {
				n = 4
			} else if strings.HasPrefix(f.s[f.i:], "u") {
				n = 6
			}
			from := f.i - 1
			if from+n > len(f.s) {
				return "", errs.Errorf("the quotes are not closed")
			}
			r, _, rest, err := strconv.UnquoteChar(f.s[from:from+n], '"')
			if err != nil || rest != "" {
				return "", errs.Errorf("cannot read %q", f.s[from:from+n])
			}
			b.WriteRune(r)
			f.i = from + n - 1
		default:
			b.WriteByte(c)
		}
	}
	return "", errs.Errorf("the quotes are not closed")
}

// plain is text without quotes: a number, true, false or nothing, else itself.
func plain(s string) any {
	switch s {
	case "true", "True", "TRUE":
		return true
	case "false", "False", "FALSE":
		return false
	case "null", "Null", "NULL", "~":
		return nil
	}
	if s[0] == '-' || s[0] >= '0' && s[0] <= '9' {
		if json.Valid([]byte(s)) {
			return json.Number(s)
		}
	}
	return s
}
