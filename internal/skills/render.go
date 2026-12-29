package skills

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/calls"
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
// are appended, as Claude Code does. A $name of the frontmatter's arguments is
// the one at its place, or nothing. What an argument says is not read again.
// vars are pairs of a variable, such as ${CLAUDE_SESSION_ID}, and its value;
// the skill's own folder is known here.
func (s Skill) Parts(args string, vars ...string) ([]Part, error) {
	body, err := s.document()
	if err != nil {
		return nil, err
	}
	f := newFiller(args, s.variables(vars))
	f.names = s.Arguments
	return f.parts(split(body)), nil
}

func (s *Skill) variables(vars []string) []string {
	vars = slices.Concat(vars, s.source.vars)
	if s.Dir != "" {
		vars = append(vars, "${CLAUDE_SKILL_DIR}", filepath.ToSlash(s.Dir))
	}
	return vars
}

// Rules are the allowed-tools with the variables filled in as Parts fills them
// into a command, quotes included: a rule covers the command written like it.
// A folder with a * in its name would make a wider rule, so that one is left out.
func (s Skill) Rules(vars ...string) (rules []string) {
	f := newFiller("", s.variables(vars))
	f.onlyVars = true
next:
	for _, rule := range s.AllowedTools {
		for i := 0; i+1 < len(f.vars); i += 2 {
			if strings.Contains(rule, f.vars[i]) && strings.Contains(f.vars[i+1], "*") {
				continue next
			}
		}
		if rule, _, err := f.fill(rule, true); err == nil {
			rules = append(rules, rule)
		}
	}
	return rules
}

// commandRE is !`command` within a line, or a block of commands.
var commandRE = lazyregexp.New("(?m)(?:^|\\s)(!`([^`\n]+)`)|^[ \t]*(```![ \t]*\n((?s:.*?)\n)??[ \t]*```)[ \t]*$")

// split divides a document into its text and its commands.
func split(doc string) (out []Part) {
	doc = strings.ReplaceAll(doc, "\r\n", "\n")
	at := 0
	for _, m := range commandRE.FindAllStringSubmatchIndex(doc, -1) {
		if m[2] < 0 {
			m = m[4:] // a block
		}
		if m[4] < 0 {
			continue // an empty one
		}
		if cmd := strings.TrimSpace(doc[m[4]:m[5]]); cmd != "" {
			out = append(out, Part{Text: doc[at:m[2]]}, Part{Text: doc[m[2]:m[3]], Command: cmd})
			at = m[3]
		}
	}
	return append(out, Part{Text: doc[at:]})
}

// filler puts the arguments of one call, and a plugin's variables, in place.
type filler struct {
	args   string
	fields []string
	vars   []string // pairs of a name and its value
	names  []string // of the arguments, for $name
	used   bool     // a placeholder took an argument
	// onlyVars leaves the placeholders of arguments alone.
	onlyVars bool
}

func newFiller(args string, vars []string) *filler {
	args = strings.TrimSpace(args)
	return &filler{args: args, fields: words(args), vars: vars}
}

// words splits arguments as a shell does: blanks part them, but not in quotes.
// A ' in a word is an apostrophe, and with a quote that does not end all
// quotes are text.
func words(args string) (out []string) {
	var b calls.Builder
	var quote rune
	in, escaped := false, false
	for _, r := range args {
		switch {
		case escaped:
			if r != '"' && r != '\'' {
				b.WriteByte('\\') // a folder on Windows
			}
			escaped = false
			b.WriteRune(r)
		case r == '\\' && quote != '\'':
			in, escaped = true, true
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\'' && !in):
			in, quote = true, r
		case quote == 0 && unicode.IsSpace(r):
			if in {
				out = append(out, b.String())
			}
			b.Reset()
			in = false
		default:
			in = true
			b.WriteRune(r)
		}
	}
	if quote != 0 {
		return strings.Fields(args)
	}
	if escaped {
		b.WriteByte('\\')
	}
	if in {
		out = append(out, b.String())
	}
	return out
}

func (f *filler) parts(list []Part) []Part {
	for i := range list {
		p := &list[i]
		if p.Command == "" {
			p.Text, _, _ = f.fill(p.Text, false)
		} else {
			p.Command, p.HasArgs, p.Err = f.fill(p.Command, true)
		}
	}
	if !f.used && f.args != "" {
		list = append(list, Part{Text: "\n\nARGUMENTS: " + f.args})
	}
	return list
}

// afterCapitals reports a $1 behind one or two capitals, such as US$1 or ID$1:
// money or a name, no argument, as in Claude Code since 2.1.347.
func afterCapitals(s string, i int) bool {
	if i+1 >= len(s) || s[i+1] < '0' || s[i+1] > '9' {
		return false
	}
	n := 0
	for n < i && s[i-1-n] >= 'A' && s[i-1-n] <= 'Z' {
		n++
	}
	if n == 0 || n > 2 {
		return false
	}
	before, _ := utf8.DecodeLastRuneInString(s[:i-n])
	return i == n || !nameRune(before)
}

var placeholderRE = lazyregexp.New(`^\$(?:ARGUMENTS(?:\[([0-9]+)\])?|([0-9]+)\b)`)

// argument reads a placeholder at the start of s. n is its length, 0 for
// none; without such an argument it stays as it is, as in Claude Code.
func (f *filler) argument(s string) (value string, n int, found bool) {
	if s == "" || s[0] != '$' || f.onlyVars {
		return "", 0, false
	}
	m := placeholderRE.FindStringSubmatch(s)
	if m == nil {
		return f.named(s)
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

// named reads a $name of the frontmatter's arguments, the longest that is
// there. One without an argument is empty, as in Claude Code.
func (f *filler) named(s string) (value string, n int, found bool) {
	for i, name := range f.names {
		rest, ok := strings.CutPrefix(s[1:], name)
		if next, _ := utf8.DecodeRuneInString(rest); !ok || len(name) < n || rest != "" && nameRune(next) {
			continue
		}
		value, n, found = "", 1+len(name), true
		if i < len(f.fields) {
			value = f.fields[i]
		}
	}
	return value, n, found
}

func nameRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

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

var (
	// plainRE is what no shell reads as more than a word.
	plainRE = lazyregexp.New(`^[\pL\pN_./:@%+,-]*$`)
	// plainPathRE is a folder's name as it is inside double quotes.
	plainPathRE = lazyregexp.New("^[^$`\"'\n\r!;|&<>()*?\\[\\]{}#]*$")

	// notSafeRE is a command where quotes do not keep an argument apart. In
	// order: what makes it uncertain where a quote ends, or evaluates even a
	// quoted word (here-documents, backquotes, $'…', arithmetic, [[ … ]],
	// ${…} with more than a name, array indexes); a program that runs its
	// arguments as a program; an interpreter with an option for that; one that
	// reads its program from a pipe.
	notSafeRE = lazyregexp.New(`<<|\x60|\(\(|\[\[|\$\[|\$['"]|\$\{[A-Za-z0-9_]*[^A-Za-z0-9_}]|[A-Za-z0-9_]\[|(?:^|[\s/;&|("'=])(?:eval|ssh|su|parallel|trap|watch|let|declare|typeset)(?:$|[\s"';)])|(?:^|[\s/;&|("'=])(?:(?:ba|da|z|k|fi|a)?sh|python[0-9.]*|perl|ruby|node|bun|deno|php|lua|osascript|pwsh|powershell)(?:\.exe)?\s+(?:-\S+\s+(?:[^-\s]\S*\s+)?)*(?:-[A-Za-z]*[ceEpr]|--(?:eval|print|command)|-[cC]ommand|eval)(?:$|[\s"'=])|\|\s*(?:\S+\s+)?(?:\S*/)?(?:(?:ba|da|z|k|fi|a)?sh|python[0-9.]*|perl|ruby|node|bun|deno|php|lua|osascript|pwsh|powershell)(?:\.exe)?\s*(?:-s?\s*)?(?:$|[;|&)\n])`)
	// languageRE is one whose first argument is a program: what is put
	// inside that program is read as part of it.
	languageRE = lazyregexp.New(`(?:^|[\s/;&|("'=])(?:[gmn]?awk|g?sed|perl|jq|yq|sqlite3|psql|mysql)(?:$|[\s"';)])`)
)

// PlainWord reports whether s is one word that a shell reads as itself.
func PlainWord(s string) bool { return s != "" && plainRE.MatchString(s) }

// fill puts the arguments into text or a command. In a command an argument
// that is more than a plain word is put in single quotes, also where the
// document has quotes around it: Claude Code's documentation says nothing of
// quotes, and there "/fix 1; rm x" is two commands. Where quotes are not
// enough the command is not used at all.
func (f *filler) fill(s string, command bool) (_ string, hasArgs bool, err error) {
	var b []byte
	var quote byte    // the quote we are in: ' or " or 0
	comment := false  // in one, up to the end of the line
	wordStart := true // a # here starts a comment
	inner := false    // "… $( …": quotes inside do not end the outer one
	for i := 0; i < len(s); {
		if n := f.escaped(s, i); n > 0 {
			b = append(b, s[i+1:i+1+n]...)
			i, wordStart = i+1+n, false
			continue
		}
		v, n, found := f.argument(s[i:])
		if found && afterCapitals(s, i) {
			v, found = s[i:i+n], false
		}
		f.used, hasArgs = f.used || found, hasArgs || found
		plain := !found || plainRE.MatchString(v)
		if n == 0 {
			v, n = f.variable(s[i:])
			if plain = plainPathRE.MatchString(v); command && plain && !plainRE.MatchString(v) &&
				quote == 0 && !inner && !comment && !strings.Contains(s, "<<") {
				v = "'" + v + "'" // its blanks do not end the word
			}
		}
		if n > 0 {
			if command && !plain {
				if comment || inner || i > 0 && s[i-1] == '$' || notSafeRE.MatchString(s) ||
					languageRE.MatchString(s) && !wholeWord(s, i, i+n, quote) {
					return s, true, errNotSafe // still a command, so that it stops the skill
				}
				v = "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
				if quote != 0 {
					v = string(quote) + v + string(quote)
				}
			}
			b = append(b, v...)
			i, wordStart = i+n, false
			continue
		}
		c := s[i]
		b = append(b, c)
		i++
		if !command {
			continue
		}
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
			b = append(b, s[i])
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
	return string(b), hasArgs, nil
}

var errNotSafe = errors.New("an argument with blanks or special characters cannot be put into this command safely; " +
	"use one plain word, or change the command so that the argument is a word of its own, such as: program \"$ARGUMENTS\"")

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
