// Package spell asks aspell, hunspell or ispell which words they do not know.
package spell

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Programs are the checkers, in the order they are looked for.
var Programs = []string{"aspell", "hunspell", "ispell"}

// Patience is how long a checker may take to answer.
const Patience = 15 * time.Second

// language is a plain dictionary name. Another one is ignored, as in Claude
// Code: a path would be a file of somebody's, "-x" an option.
var language = lazyregexp.New(`^[A-Za-z][A-Za-z0-9_-]{0,40}$`)

// Checker is a program and its dictionary.
type Checker struct {
	path string
	args []string
	dir  string
}

// Find looks for the program name ("" or "auto" for the first there is).
func Find(name, lang string) (*Checker, error) {
	list := Programs
	if name != "" && name != "auto" {
		if !slices.Contains(Programs, name) {
			return nil, errs.Errorf("spellcheck.checker: %q is not valid (want aspell, hunspell, ispell or auto)", name)
		}
		list = []string{name}
	}
	for _, p := range list {
		path, err := exec.LookPath(p) // none of the folder this runs in
		if err != nil {
			continue
		}
		c := &Checker{path: path, args: []string{"-a"}}
		switch p { // UTF-8 in and out; ispell takes what its dictionary has
		case "aspell":
			c.args = append(c.args, "--encoding=utf-8")
		case "hunspell":
			c.args = append(c.args, "-i", "utf-8")
		}
		if language.MatchString(lang) {
			c.args = append(c.args, "-d", lang)
		}
		// hunspell looks for dictionaries in the folder it runs in, too.
		if c.dir, err = os.UserHomeDir(); err != nil {
			c.dir = os.TempDir()
		}
		return c, nil
	}
	if len(list) > 1 {
		return nil, errs.Errorf("spelling is not checked: aspell, hunspell and ispell are not installed")
	}
	return nil, errs.Errorf("spelling is not checked: %s is not installed", name)
}

// Unknown returns those of words that the dictionary does not know.
func (c *Checker) Unknown(ctx context.Context, words []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, Patience)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.path, c.args...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = c.dir, envvar.WithoutTelemetry(os.Environ()), time.Second
	// "^" before a line says that it is text and no command.
	cmd.Stdin = strings.NewReader("^" + strings.Join(words, "\n^") + "\n")
	var out, complaint bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &complaint
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		first, _, _ := strings.Cut(strings.TrimSpace(complaint.String()), "\n")
		return nil, errs.Errorf("spelling is not checked: %s: %w", first, err)
	}
	return answers(out.String(), words)
}

// answers reads ispell's format: a line about itself, then for each line of
// text one line a word and an empty one. "&", "#" and "?" are unknown words.
func answers(out string, words []string) (unknown []string, err error) {
	banner, rest, _ := strings.Cut(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	if !strings.HasPrefix(banner, "@(#)") {
		return nil, errs.Errorf("spelling is not checked: the checker does not answer as ispell does")
	}
	at := 0
	for line := range strings.Lines(rest) {
		switch line = strings.TrimSuffix(line, "\n"); {
		case line == "":
			at++
		case at < len(words) && strings.ContainsRune("&#?", rune(line[0])):
			if n := len(unknown); n == 0 || unknown[n-1] != words[at] {
				unknown = append(unknown, words[at])
			}
		}
	}
	if at < len(words) {
		return nil, errs.Errorf("spelling is not checked: the checker stopped half-way")
	}
	return unknown, nil
}

// Word is a word in a text, at the runes From to To.
type Word struct {
	Text     string
	From, To int
}

var code = lazyregexp.New("```[^`]*(```|$)|`[^`]*(`|$)")

// Words are the words of a line that somebody wrote as words: no commands,
// mentions, addresses, paths, flags, names of code, and nothing in backticks.
func Words(line string) (out []Word) {
	text := []rune(line)
	hidden := make([]bool, len(text))
	for _, loc := range code.FindAllStringIndex(line, -1) {
		from := len([]rune(line[:loc[0]]))
		for i := range []rune(line[loc[0]:loc[1]]) {
			hidden[from+i] = true
		}
	}
	for i := 0; i < len(text); {
		if hidden[i] || unicode.IsSpace(text[i]) {
			i++
			continue
		}
		from := i
		for i < len(text) && !hidden[i] && !unicode.IsSpace(text[i]) {
			i++
		}
		if !isCode(string(text[from:i])) {
			out = append(out, split(text, from, i)...)
		}
	}
	return out
}

// isCode reports whether a run of characters without a space is none of words.
func isCode(run string) bool {
	if strings.Contains(run, "()") {
		return true
	}
	run = strings.TrimLeft(run, `"'([{<“‘«`)
	run = strings.TrimRight(run, `"')]}>”’».,;:!?…`)
	return run == "" || strings.ContainsAny(run, `/\@=_$#~*|<>{}[]&%+`) || run[0] == '-' ||
		strings.Contains(run, "::") || inner(run)
}

// inner finds a dot or colon between two letters: main.go, example.org, a:b.
func inner(run string) bool {
	r := []rune(run)
	for i := 1; i < len(r)-1; i++ {
		if (r[i] == '.' || r[i] == ':') && unicode.IsLetter(r[i-1]) && unicode.IsLetter(r[i+1]) {
			return true
		}
	}
	return false
}

func split(text []rune, from, to int) (out []Word) {
	letter := func(i int) bool { return i >= from && i < to && (unicode.IsLetter(text[i]) || unicode.IsMark(text[i])) }
	for i := from; i < to; i++ {
		if !letter(i) && !unicode.IsDigit(text[i]) {
			continue
		}
		start, plain := i, true
		for ; i < to; i++ {
			switch {
			case unicode.IsDigit(text[i]):
				plain = false
			case letter(i):
				if i > start && unicode.IsUpper(text[i]) || unicode.In(text[i], withoutSpaces...) {
					plain = false
				}
			case (text[i] == '\'' || text[i] == '’') && i > start && letter(i-1) && letter(i+1):
			default:
				goto end
			}
		}
	end:
		if plain && i-start > 1 {
			out = append(out, Word{strings.ReplaceAll(string(text[start:i]), "’", "'"), start, i})
		}
	}
	return out
}

// withoutSpaces are scripts whose words nothing separates.
var withoutSpaces = []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar}
