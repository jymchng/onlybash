package skills

import (
	"errors"
	"strconv"
	"strings"
	"unicode"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// A skill may hold commands that run before the model reads it, as in Claude
// Code: !`command` at the start of a line or after a blank, and a fenced
// block opened with ```!. Parts reads the document once, so neither an
// argument nor the output of a command can add a command. This package only
// finds them; internal/runtime decides about them and runs them.

// Part is a piece of a skill's instructions: text for the model or a command.
type Part struct {
	Text string // the text; of a command what the document says
	// Command is what would run, the arguments filled in and quoted; "" for
	// text. HasArgs says that it has some.
	Command string
	HasArgs bool
	// Err says why an argument cannot be put into the command.
	Err error
}

// Parts returns the instructions for "/<name> args", in order: $ARGUMENTS is
// replaced by args, $0, $1 … (or $ARGUMENTS[0] …) by one of the arguments
// between blanks, \$1 stays $1, and when no placeholder took an argument they
// are appended, as Claude Code does. What an argument says is not read again.
func (s Skill) Parts(args string) ([]Part, error) {
	body, err := s.document()
	if err != nil {
		return nil, err
	}
	return newFiller(args, s.source.vars).parts(split(body)), nil
}

// inlineRE is !`command` within a line.
var inlineRE = lazyregexp.New("(?m)(^|\\s)(!`([^`\n]+)`)")

// split divides a document into its text and its commands.
func split(doc string) (out []Part) {
	var text strings.Builder
	flush := func() {
		if t := text.String(); t != "" {
			at := 0
			for _, m := range inlineRE.FindAllStringSubmatchIndex(t, -1) {
				cmd := strings.TrimSpace(t[m[6]:m[7]])
				if cmd == "" {
					continue
				}
				out = append(out, Part{Text: t[at:m[4]]}, Part{Text: t[m[4]:m[5]], Command: cmd})
				at = m[1]
			}
			out = append(out, Part{Text: t[at:]})
		}
		text.Reset()
	}
	lines := strings.SplitAfter(strings.ReplaceAll(doc, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "```!" {
			end := i + 1
			for end < len(lines) && strings.TrimSpace(lines[end]) != "```" {
				end++
			}
			if cmd := strings.TrimSpace(strings.Join(lines[i+1:min(end, len(lines))], "")); end < len(lines) && cmd != "" {
				flush()
				block := strings.Join(lines[i:end+1], "")
				out = append(out, Part{Text: strings.TrimRight(block, "\n"), Command: cmd})
				if strings.HasSuffix(block, "\n") {
					text.WriteString("\n")
				}
				i = end
				continue
			}
		}
		text.WriteString(lines[i])
	}
	flush()
	return out
}

// filler puts the arguments of one call, and a plugin's variables, in place.
type filler struct {
	args   string
	fields []string
	vars   []string // pairs of a name and its value
	used   bool     // a placeholder took an argument
}

func newFiller(args string, vars []string) *filler {
	args = strings.TrimSpace(args)
	return &filler{args: args, fields: strings.Fields(args), vars: vars}
}

func (f *filler) parts(list []Part) []Part {
	for i := range list {
		p := &list[i]
		if p.Command == "" {
			p.Text = f.text(p.Text)
			continue
		}
		p.Command, p.HasArgs, p.Err = f.command(p.Command)
	}
	if !f.used && f.args != "" {
		list = append(list, Part{Text: "\n\nARGUMENTS: " + f.args})
	}
	return list
}

var placeholderRE = lazyregexp.New(`^\$(?:ARGUMENTS(?:\[([0-9]+)\])?|([0-9]+)\b)`)

// argument reads a placeholder at the start of s. n is its length, 0 for
// none; without such an argument it stays as it is, as in Claude Code.
func (f *filler) argument(s string) (value string, n int, found bool) {
	if s == "" || s[0] != '$' {
		return "", 0, false
	}
	m := placeholderRE.FindStringSubmatch(s)
	if m == nil {
		return "", 0, false
	}
	if index := m[1] + m[2]; index != "" {
		i, err := strconv.Atoi(index)
		if err != nil || i >= len(f.fields) {
			return m[0], len(m[0]), false
		}
		return f.fields[i], len(m[0]), true
	}
	return f.args, len(m[0]), true
}

func (f *filler) variable(s string) (value string, n int) {
	if strings.HasPrefix(s, "${") {
		for i := 0; i+1 < len(f.vars); i += 2 {
			if strings.HasPrefix(s, f.vars[i]) {
				return f.vars[i+1], len(f.vars[i])
			}
		}
	}
	return "", 0
}

// escaped reports a placeholder at s[i:] with a backslash before it that is
// not itself after one: it stands for its own text.
func (f *filler) escaped(s string, i int) (n int) {
	if s[i] == '\\' && (i == 0 || s[i-1] != '\\') {
		_, n, _ = f.argument(s[i+1:])
	}
	return n
}

func (f *filler) text(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if n := f.escaped(s, i); n > 0 {
			b.WriteString(s[i+1 : i+1+n])
			i += 1 + n
		} else if v, n, found := f.argument(s[i:]); n > 0 {
			f.used = f.used || found
			b.WriteString(v)
			i += n
		} else if v, n := f.variable(s[i:]); n > 0 {
			b.WriteString(v)
			i += n
		} else {
			b.WriteByte(s[i])
			i++
		}
	}
	return b.String()
}

var (
	// plainRE is what no shell reads as more than a word.
	plainRE = lazyregexp.New(`^[\pL\pN_./:@%+,-]*$`)
	// plainPathRE is a folder's name as it is inside double quotes.
	plainPathRE = lazyregexp.New("^[^$`\"'\n\r!;|&<>()*?\\[\\]{}#]*$")

	// unclearRE is what makes it uncertain where a quote ends, or evaluates
	// even a quoted word: here-documents, backquotes, $'…', arithmetic,
	// [[ … ]], ${…} with more than a name, array indexes.
	unclearRE = lazyregexp.New("<<|`|\\(\\(|\\[\\[|\\$\\[|\\$['\"]|\\$\\{[A-Za-z0-9_]*[^A-Za-z0-9_}]|[A-Za-z0-9_]\\[")
	// evaluatesRE is a program that runs its arguments as a program; codeRE an
	// interpreter with an option for that; inputRE one that reads its program
	// from a pipe.
	evaluatesRE = lazyregexp.New(`(?:^|[\s/;&|("'=])(?:eval|ssh|su|parallel|trap|watch|let|declare|typeset)(?:$|[\s"';)])`)
	codeRE      = lazyregexp.New(`(?:^|[\s/;&|("'=])(?:(?:ba|da|z|k|fi|a)?sh|python[0-9.]*|perl|ruby|node|bun|deno|php|lua|osascript|pwsh|powershell)(?:\.exe)?\s+(?:-\S+\s+(?:[^-\s]\S*\s+)?)*(?:-[A-Za-z]*[ceEpr]|--(?:eval|print|command)|-[cC]ommand|eval)(?:$|[\s"'=])`)
	inputRE     = lazyregexp.New(`\|\s*(?:\S+\s+)?(?:\S*/)?(?:(?:ba|da|z|k|fi|a)?sh|python[0-9.]*|perl|ruby|node|bun|deno|php|lua|osascript|pwsh|powershell)(?:\.exe)?\s*(?:-s?\s*)?(?:$|[;|&)\n])`)
	// languageRE is one whose first argument is a program: what is put
	// inside that program is read as part of it.
	languageRE = lazyregexp.New(`(?:^|[\s/;&|("'=])(?:[gmn]?awk|g?sed|perl|jq|yq|sqlite3|psql|mysql)(?:$|[\s"';)])`)
)

// PlainWord reports whether s is one word that a shell reads as itself.
func PlainWord(s string) bool { return s != "" && plainRE.MatchString(s) }

// command fills a command in. An argument that is more than a plain word is
// put in single quotes, also where the document has quotes around it: Claude
// Code's documentation says nothing of quotes, and there "/fix 1; rm x" is
// two commands. Where quotes are not enough the command is not used at all.
func (f *filler) command(s string) (_ string, hasArgs bool, err error) {
	var b strings.Builder
	var quote byte    // the quote we are in: ' or " or 0
	comment := false  // in one, up to the end of the line
	wordStart := true // a # here starts a comment
	inner := false    // "… $( …": quotes inside do not end the outer one
	put := func(v string, plain bool, from, to int) {
		if plain || err != nil {
			b.WriteString(v)
			return
		}
		switch {
		case comment, inner, from > 0 && s[from-1] == '$', unclearRE.MatchString(s), evaluatesRE.MatchString(s), codeRE.MatchString(s), inputRE.MatchString(s),
			languageRE.MatchString(s) && !wholeWord(s, from, to, quote):
			err = errors.New("an argument with blanks or special characters cannot be put into this command safely; " +
				"use one plain word, or change the command so that the argument is a word of its own, such as: program \"$ARGUMENTS\"")
			return
		}
		v = "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
		if quote != 0 {
			v = string(quote) + v + string(quote)
		}
		b.WriteString(v)
	}
	for i := 0; i < len(s); {
		if n := f.escaped(s, i); n > 0 {
			b.WriteString(s[i+1 : i+1+n])
			i, wordStart = i+1+n, false
			continue
		}
		if v, n, found := f.argument(s[i:]); n > 0 {
			f.used, hasArgs = f.used || found, hasArgs || found
			put(v, !found || plainRE.MatchString(v), i, i+n)
			i, wordStart = i+n, false
			continue
		}
		if v, n := f.variable(s[i:]); n > 0 {
			put(v, plainPathRE.MatchString(v), i, i+n)
			i, wordStart = i+n, false
			continue
		}
		c := s[i]
		b.WriteByte(c)
		i++
		switch {
		case comment:
			comment = c != '\n'
			wordStart = !comment
			continue
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case c == '\\' && i < len(s):
			b.WriteByte(s[i])
			i++
			if s[i-1] == '\n' {
				continue // the line goes on, and so does the word
			}
		case quote == '"':
			if c == '"' {
				quote = 0
			}
			inner = inner || c == '$' && i < len(s) && s[i] == '('
		case c == '\'' || c == '"':
			quote = c
		case c == '#' && wordStart:
			comment = true
		}
		wordStart = quote == 0 && strings.IndexByte(" \t\n;|&()<>", c) >= 0
	}
	return b.String(), hasArgs, err
}

// wholeWord reports whether s[from:to] is a word of its own, or all there is
// between two quotes that are one.
func wholeWord(s string, from, to int, quote byte) bool {
	if quote != 0 {
		if from == 0 || to >= len(s) || s[from-1] != quote || s[to] != quote {
			return false
		}
		from, to = from-1, to+1
	}
	blank := func(c byte) bool { return strings.IndexByte(" \t\n;|&()", c) >= 0 }
	return (from == 0 || blank(s[from-1])) && (to == len(s) || blank(s[to]))
}

// Hidden returns command with its control characters, except tabs and line
// ends, shown as a replacement character, and whether it has any.
func Hidden(command string) (shown string, has bool) {
	shown = strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return unicode.ReplacementChar
		}
		return r
	}, command)
	return shown, shown != command
}
