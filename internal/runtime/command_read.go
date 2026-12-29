package runtime

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// This file reads a shell line for the deny and ask rules (card #150): which
// commands it runs, also inside $(…), `…`, (…) and loops, and which files the
// well-known ones and the redirections name. It only ever adds a refusal or a
// question, so what it cannot tell (variables, globs, scripts, programs it
// does not know) it leaves alone; the sandbox is the limit for those.

// simpleCommand is one command of a line.
type simpleCommand struct {
	text   string // from its first word on, without wrappers
	words  []shellWord
	redirs []redirection
	docs   []int // its here-documents, in commandReader.texts
	nested bool  // inside a substitution
	// prefixed is set when an assignment or a wrapper stood before the
	// program; loaded when that can change what runs (LD_PRELOAD=, xargs).
	prefixed, loaded bool
	fed              bool        // xargs adds words
	sets             []shellWord // the assignments before the program
	input            *string     // its here-document or here-string
}

type shellWord struct {
	text   string // without quotes
	start  int    // offset in the line
	quoted bool
	// open is set when the shell puts something in the place of a part of
	// the word: a variable, a substitution, a glob or braces.
	open  bool
	subst bool // the output of a command is part of it; text lacks it
}

type redirection struct {
	read, write bool
	adds        bool // >>
	target      shellWord
}

// maxNesting bounds the substitutions inside each other.
const maxNesting = 50

type commandReader struct {
	s    string
	cmds []simpleCommand
	// texts are the here-documents that reach their command as they stand,
	// with a quoted delimiter; nil for others.
	texts []*string
	// odd is set where shells differ or this reader may be wrong. It does
	// not matter to a refusal, but such a line is not approved for what is
	// read here.
	odd bool
}

// readCommands are the simple commands of a line.
//
//go:noinline
func readCommands(line string) []simpleCommand {
	return newCommandReader(line).cmds
}

func newCommandReader(line string) *commandReader {
	r := &commandReader{s: line}
	r.list(0, 0, 0)
	r.findHome()
	return r
}

// findHome puts the home folder in the place of $HOME at the start of a word,
// and in a cd without a folder: commands know it (sandbox.Policy.Inherit), so
// what is checked has to be what the shell will use.
func (r *commandReader) findHome() {
	home := expandHome("~")
	if home == "~" || strings.Contains(r.s, "HOME=") {
		return
	}
	put := func(w *shellWord) {
		for _, v := range []string{"$HOME", "${HOME}"} {
			rest, ok := strings.CutPrefix(w.text, v)
			if ok && w.open && !w.subst && (rest == "" || rest[0] == '/') && !strings.ContainsAny(rest, `${\`) {
				*w = shellWord{text: home + rest, start: w.start, quoted: true, open: strings.ContainsAny(rest, "*?[")}
				return
			}
		}
	}
	for i := range r.cmds {
		c := &r.cmds[i]
		for j := range c.words {
			put(&c.words[j])
		}
		for j := range c.redirs {
			put(&c.redirs[j].target)
		}
		if len(c.words) == 0 || c.words[0].text != "cd" {
			continue
		}
		for len(c.words) > 1 && (c.words[1].text == "--" || c.words[1].text == "-L" || c.words[1].text == "-P") {
			c.words = append(c.words[:1], c.words[2:]...)
		}
		if len(c.words) == 1 {
			c.words = append(c.words, shellWord{text: home, start: c.words[0].start, quoted: true})
		}
	}
}

// oddVariable reports a ${…} that is more than a name: quotes in it nest in
// ways this reader does not follow.
func oddVariable(s string) bool {
	rest, ok := strings.CutPrefix(s, "${")
	if !ok {
		return false
	}
	name, _, ok := strings.Cut(rest, "}")
	return !ok || !isVarName(name)
}

// hereDoc is a here-document whose body starts at the next line.
type hereDoc struct {
	end          string
	tabs, quoted bool
	body         *string
	text         int // in commandReader.texts
}

// list reads commands from i up to the closing character of a substitution
// (0 for none) and returns the offset after it.
func (r *commandReader) list(i int, closing byte, depth int) int {
	var cmd simpleCommand
	var word *shellWord
	var text []byte
	var redir string // the operator whose target comes next
	var docs []hereDoc
	parens := 0

	begin := func(at int) {
		if word == nil {
			word, text = &shellWord{start: at}, nil
		}
	}
	endWord := func() {
		if word == nil {
			return
		}
		w := *word
		w.text = string(text)
		word = nil
		switch op := redir; op {
		case "":
			cmd.words = append(cmd.words, w)
		case "<<", "<<-":
			if parens > 1 {
				r.odd = true
				break // ((x << 2))
			}
			r.odd = r.odd || w.open || parens > 0
			cmd.input = new(string)
			docs = append(docs, hereDoc{end: w.text, tabs: op == "<<-", quoted: w.quoted, body: cmd.input, text: len(r.texts)})
			cmd.docs = append(cmd.docs, len(r.texts))
			r.texts = append(r.texts, nil)
		case "<<<":
			in := w.text
			if cmd.input = &in; w.subst {
				in = "$_ " + in // the text lacks the output
			}
		case "<&", ">&":
			if strings.Trim(w.text, "0123456789-") != "" { // not a descriptor
				cmd.redirs = append(cmd.redirs, redirection{write: op == ">&", read: op == "<&", target: w})
			}
		default:
			cmd.redirs = append(cmd.redirs, redirection{read: op[0] == '<', write: strings.Contains(op, ">"), adds: strings.Contains(op, ">>"), target: w})
		}
		redir = ""
	}
	endCommand := func(at int) {
		endWord()
		redir = ""
		if len(cmd.words)+len(cmd.redirs) > 0 {
			cmd.nested = depth > 0
			if unwrap(&cmd); len(cmd.words) > 0 {
				cmd.text = strings.TrimSpace(r.s[cmd.words[0].start:at])
			}
			r.cmds = append(r.cmds, cmd)
		}
		cmd = simpleCommand{}
	}

	for i < len(r.s) {
		c := r.s[i]
		var next byte
		if i+1 < len(r.s) {
			next = r.s[i+1]
		}
		switch {
		case closing != 0 && c == closing && (c == '`' || parens == 0):
			endCommand(i)
			return i + 1
		case c == '\\' && next == '\n':
			i += 2
		case c == '\\' && i+1 < len(r.s):
			begin(i)
			word.quoted = true
			text = append(text, next)
			i += 2
		case c == '\'' || c == '$' && next == '\'':
			begin(i)
			word.quoted = true
			if c == '$' { // $'…' has escapes
				r.odd = true
				word.open = true
				for i += 2; i < len(r.s) && r.s[i] != '\''; i++ {
					if r.s[i] == '\\' {
						i++
					}
				}
				i++
				continue
			}
			end := strings.IndexByte(r.s[i+1:], '\'')
			if end < 0 {
				end = len(r.s) - i - 1
			}
			text = append(text, r.s[i+1:i+1+end]...)
			i += end + 2
		case c == '"':
			begin(i)
			word.quoted = true
			i = r.double(i+1, '"', depth, word, &text)
		case (c == '$' || c == '<' || c == '>') && next == '(' && depth < maxNesting:
			begin(i)
			word.open, word.subst = true, true
			i = r.list(i+2, ')', depth+1)
		case c == '`' && depth < maxNesting:
			begin(i)
			word.open, word.subst = true, true
			i = r.list(i+1, '`', depth+1)
		case c == '#' && word == nil:
			for i < len(r.s) && r.s[i] != '\n' {
				i++
			}
		case c == ' ' || c == '\t' || c == '\r':
			endWord()
			i++
		case c == '\n':
			endCommand(i)
			i = r.bodies(i+1, docs, depth)
			docs = nil
		case c == '<' || c == '>' || c == '&' && next == '>':
			if word != nil && !word.quoted && strings.Trim(string(text), "0123456789") == "" {
				word = nil // the descriptor in 2>file
			}
			endWord()
			for _, op := range []string{"&>>", "<<<", "<<-", "&>", ">>", ">|", ">&", "<<", "<>", "<&", ">", "<"} {
				if strings.HasPrefix(r.s[i:], op) {
					redir = op
					i += len(op)
					break
				}
			}
		case strings.IndexByte(";&|()", c) >= 0:
			// ls () (…) gives ls another meaning.
			r.odd = r.odd || c == '(' && (word != nil || len(cmd.words) > 0)
			endCommand(i)
			if c == '(' {
				parens++
			} else if c == ')' && parens > 0 {
				parens--
			}
			i++
		default:
			begin(i)
			if strings.IndexByte("$*?[{", c) >= 0 {
				word.open = true
			}
			r.odd = r.odd || c < ' ' || c == '$' && oddVariable(r.s[i:])
			text = append(text, c)
			i++
		}
	}
	endCommand(len(r.s))
	return i
}

// double reads text in which only $ ` and \ are special, up to closing, and
// returns the offset after it. word may be nil.
func (r *commandReader) double(i int, closing byte, depth int, word *shellWord, text *[]byte) int {
	for i < len(r.s) {
		c := r.s[i]
		var next byte
		if i+1 < len(r.s) {
			next = r.s[i+1]
		}
		switch {
		case closing != 0 && c == closing:
			return i + 1
		case c == '\\' && next != 0:
			if strings.IndexByte("$`\"\\\n", next) < 0 {
				*text = append(*text, c)
			}
			if next != '\n' {
				*text = append(*text, next)
			}
			i += 2
		case c == '$' && next == '(' && depth < maxNesting:
			word.open, word.subst = true, true
			i = r.list(i+2, ')', depth+1)
		case c == '`' && depth < maxNesting:
			word.open, word.subst = true, true
			i = r.list(i+1, '`', depth+1)
		default:
			// A $ before one of these names nothing: "end$", "a$|b".
			if c == '$' && next != 0 && next != closing && strings.IndexByte("|) ", next) < 0 {
				word.open = true
				r.odd = r.odd || oddVariable(r.s[i:])
			}
			*text = append(*text, c)
			i++
		}
	}
	return i
}

// bodies skips the here-documents that start at i. The shell runs the
// substitutions in one whose delimiter is not quoted.
func (r *commandReader) bodies(i int, docs []hereDoc, depth int) int {
	for _, d := range docs {
		start := i
		end := len(r.s)
		for i < len(r.s) {
			line, _, _ := strings.Cut(r.s[i:], "\n")
			at := i
			i = min(i+len(line)+1, len(r.s))
			if d.tabs {
				line = strings.TrimLeft(line, "\t")
			}
			if line == d.end {
				end = at
				break
			}
		}
		*d.body = r.s[start:end]
		if d.quoted && !d.tabs {
			text := r.s[start:end]
			r.texts[d.text] = &text
		}
		if !d.quoted && depth < maxNesting {
			// A line that ends in \ hides the delimiter after it.
			r.odd = r.odd || strings.Contains(r.s[start:end], "\\\n")
			sub := &commandReader{s: r.s[start:end]}
			sub.double(0, 0, depth+1, &shellWord{}, new([]byte))
			r.odd = r.odd || sub.odd
			r.cmds = append(r.cmds, sub.cmds...)
		}
	}
	return i
}

// shellWords come before a command without being one.
var shellWords = []string{"if", "then", "elif", "else", "while", "until", "do", "!", "{"}

// unwrap drops what stands before the program: words of the shell's grammar,
// assignments and wrappers.
func unwrap(c *simpleCommand) {
	for len(c.words) > 0 {
		w := c.words[0]
		name, _, assign := strings.Cut(w.text, "=")
		assign = assign && isVarName(strings.TrimSuffix(name, "+"))
		if slices.Contains(shellWords, w.text) || assign {
			if assign {
				c.prefixed, c.sets = true, append(c.sets, w)
				c.loaded = c.loaded || name != "NO_COLOR" && name != "LANG" && !strings.HasPrefix(name, "LC_")
			}
			c.words = c.words[1:]
			continue
		}
		run, ok := wrappers[w.text]
		if !ok || onlyLooks(w.text, c.words[1:]) || w.text == "xargs" && len(c.words) > 1 && strings.HasPrefix(c.words[1].text, "-") {
			return // xargs with options is matched as itself
		}
		rest := run.command(c.words[1:])
		if len(rest) == 0 {
			return
		}
		c.sets = append(c.sets, assigned(c.words[1:], rest)...)
		c.words, c.prefixed = rest, true
		c.fed = c.fed || w.text == "xargs" // more words come from its input
		c.loaded = c.loaded || c.fed
	}
}

// assigned are the variables that a wrapper's arguments set for rest, the
// program at their end: env NAME=value program.
func assigned(args, rest []shellWord) (sets []shellWord) {
	for _, w := range args[:max(0, len(args)-len(rest))] {
		if name, _, ok := strings.Cut(w.text, "="); ok && isVarName(name) {
			sets = append(sets, w)
		}
	}
	return sets
}

func isVarName(s string) bool {
	for i, r := range s {
		if r != '_' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return s != ""
}

// How a program uses the files named in its arguments.
const (
	readsAll    = iota + 1 // every operand
	readsRest              // every operand but the first, which is a pattern or a script
	writesAll              // makes, changes or deletes every operand
	copies                 // reads all but the last, which it writes
	moves                  // changes them all
	writesAfter            // changes every operand but the first (chmod)
)

var filePrograms = map[string]int{
	"cat": readsAll, "head": readsAll, "tail": readsAll, "less": readsAll, "more": readsAll, "nl": readsAll, "tac": readsAll,
	"wc": readsAll, "sort": readsAll, "uniq": readsAll, "cut": readsAll, "paste": readsAll, "column": readsAll, "fold": readsAll, "rev": readsAll,
	"od": readsAll, "xxd": readsAll, "hexdump": readsAll, "strings": readsAll, "base64": readsAll,
	"diff": readsAll, "cmp": readsAll, "comm": readsAll, "md5sum": readsAll, "sha1sum": readsAll, "sha256sum": readsAll,
	"source": readsAll, ".": readsAll,
	"grep": readsRest, "egrep": readsRest, "fgrep": readsRest, "rg": readsRest, "sed": readsRest, "awk": readsRest, "jq": readsRest,
	"tee": writesAll, "rm": writesAll, "rmdir": writesAll, "unlink": writesAll, "touch": writesAll, "mkdir": writesAll, "truncate": writesAll, "shred": writesAll,
	"cp": copies, "install": copies, "ln": copies, "mv": moves, "chmod": writesAfter, "chown": writesAfter,
}

// fileUse is a file that a line names.
type fileUse struct {
	paths       []string // absolute: as named, and where its links lead
	read, write bool
}

// maxDirs bounds the folders that relative paths are looked up in.
const maxDirs = 8

// filesOf are the files the commands name. A relative path after a cd is
// looked up in every folder the line may be in by then.
func filesOf(cmds []simpleCommand, root string) []fileUse {
	var out []fileUse
	type use struct {
		path        string
		read, write bool
	}
	seen := map[use]bool{} // following links costs system calls
	put := func(path string, read, write bool) {
		if u := (use{path, read, write}); !seen[u] {
			seen[u] = true
			out = append(out, fileUse{paths: withTarget(root, path), read: read, write: write})
		}
	}
	dirs := []string{root}
	add := func(w shellWord, read, write bool) {
		p := w.text
		if p == "" || p == "-" || w.open {
			return
		}
		if !w.quoted {
			p = expandHome(p)
		}
		if filepath.IsAbs(p) {
			put(p, read, write)
			return
		}
		for _, d := range dirs {
			// Not cleaned: after a link, .. is above the link's target.
			put(d+string(filepath.Separator)+p, read, write)
		}
	}
	for _, c := range cmds {
		for _, r := range c.redirs {
			add(r.target, r.read, r.write)
		}
		if len(c.words) == 0 {
			continue
		}
		name := filepath.Base(c.words[0].text)
		if name == "cd" && len(c.words) == 2 && !c.words[1].open && len(dirs) < maxDirs {
			to := c.words[1].text
			if !c.words[1].quoted {
				to = expandHome(to)
			}
			if !filepath.IsAbs(to) {
				to = filepath.Join(dirs[len(dirs)-1], to)
			}
			dirs = append(dirs, to)
		}
		programFiles(c, add)
	}
	return out
}

// programFiles are the files that a well-known program gets as arguments.
func programFiles(c simpleCommand, add func(w shellWord, read, write bool)) {
	name := filepath.Base(c.words[0].text)
	use := filePrograms[name]
	for _, w := range outputFiles(c) {
		add(w, false, true)
	}
	if name == "dd" {
		for _, w := range c.words[1:] {
			for prefix, read := range map[string]bool{"if=": true, "of=": false} {
				if p, ok := strings.CutPrefix(w.text, prefix); ok {
					w := w
					w.text = p
					add(w, read, !read)
				}
			}
		}
	}
	if use == 0 {
		return
	}
	files, opts := operands(c.words[1:], use == readsRest)
	if (use == readsRest && !opts.pattern || use == writesAfter) && len(files) > 0 {
		files = files[1:]
	}
	for i, w := range files {
		last := i == len(files)-1 && i > 0
		switch use {
		case readsAll, readsRest:
			add(w, true, name == "sed" && opts.inPlace)
		case writesAll, writesAfter:
			add(w, false, true)
		case moves:
			add(w, !last, true)
		case copies:
			// With -t the last operand is one more source.
			add(w, !last || opts.target, last || opts.target)
		}
		if last && (use == copies || use == moves) {
			// The last operand may be a folder to put the others in.
			for _, src := range files[:i] {
				if !src.open {
					in := w
					in.text = path.Join(w.text, filepath.Base(src.text)) // as the shell writes it
					add(in, false, true)
				}
			}
		}
	}
}

// outputFiles are the files that programs which otherwise only read write
// when an option or a second operand says so.
func outputFiles(c simpleCommand) (out []shellWord) {
	if len(c.words) == 0 {
		return nil
	}
	name, args := filepath.Base(c.words[0].text), c.words[1:]
	if f := homeSettings(c); f != "" {
		out = append(out, shellWord{text: expandHome("~") + "/" + f, start: c.words[0].start, quoted: true})
	}
	switch name {
	case "sort", "tree", "git":
		for i, w := range args {
			rest, long := strings.CutPrefix(w.text, "--output")
			if !long && name != "git" {
				rest, long = strings.CutPrefix(w.text, "-o")
			}
			if !long || strings.HasPrefix(rest, "-") {
				continue // --output-indicator-new
			}
			if w.text = strings.TrimPrefix(rest, "="); w.text != "" {
				out = append(out, w)
			} else if i+1 < len(args) {
				out = append(out, args[i+1])
			}
		}
	case "uniq", "xxd":
		files, _ := operands(args, false)
		files = slices.DeleteFunc(files, func(w shellWord) bool { return strings.Trim(w.text, "0123456789") == "" && !w.open })
		if len(files) > 1 {
			out = files[1:]
		}
	}
	return out
}

// settingsCommands change a file of the home folder: a program's own command
// for its settings, which can name programs to run.
var settingsCommands = []struct {
	file string
	is   *lazyregexp.Regexp
}{
	{".gitconfig", lazyregexp.New(`^git (.* )?config (.* )?(--unset\S*|--edit|-e|--re\S+-section|edit|[^-\s]\S* \S* )`)},
	{".npmrc", lazyregexp.New(`^(npm set|(npm|pnpm|yarn) (.* )?(config|c) (set|delete|rm|edit)) `)},
	{".config/go/env", lazyregexp.New(`^go env (.* )?-[wu] `)},
	{".config/pip/pip.conf", lazyregexp.New(`^pip3? (.* )?config (.* )?(set|unset|edit) `)},
}

var gitConfigReads = lazyregexp.New(` (--list|-l|--get\S*|get|list) `)

// homeSettings is the file of the home folder such a command changes, or "".
func homeSettings(c simpleCommand) string {
	line := filepath.Base(c.words[0].text) + " "
	for _, w := range c.words[1:] {
		line += w.text + " "
	}
	for i, s := range settingsCommands {
		if s.is.MatchString(line) && (i > 0 || strings.Contains(line, " --global ") && !gitConfigReads.MatchString(line)) {
			return s.file
		}
	}
	return ""
}

type optionsSeen struct {
	pattern bool // the pattern or script came with an option
	inPlace bool
	target  bool
}

// operands are the words that are not options. An option's separate value
// counts as an operand, which can only add a file that is not there. script
// says that -e and -f bring what is otherwise the first operand.
func operands(words []shellWord, script bool) (files []shellWord, seen optionsSeen) {
	for i := 0; i < len(words); i++ {
		w := words[i]
		if w.text == "--" {
			return append(files, words[i+1:]...), seen
		}
		if len(w.text) < 2 || w.text[0] != '-' {
			files = append(files, w)
			continue
		}
		long := strings.HasPrefix(w.text, "--")
		switch {
		case !long && strings.Contains(w.text, "t") || strings.HasPrefix(w.text, "--target"):
			seen.target = true
		case !long && strings.Contains(w.text, "i") || strings.HasPrefix(w.text, "--in-place"):
			seen.inPlace = true
		}
		if script {
			switch {
			case !long && strings.HasSuffix(w.text, "e"), w.text == "--regexp", w.text == "--expression":
				seen.pattern = true
				i++ // the pattern
			case !long && strings.HasSuffix(w.text, "f"), strings.HasPrefix(w.text, "--file"), strings.HasPrefix(w.text, "--regexp="), strings.HasPrefix(w.text, "--expression="):
				seen.pattern = true
			}
		}
	}
	return files, seen
}

// withTarget is path and, when it goes through a link, where that leads.
func withTarget(root, path string) []string {
	clean := filepath.Clean(path)
	if to := linkTarget(root, path); to != clean {
		return []string{clean, to}
	}
	return []string{clean}
}

// linkTarget is path with its links followed, written under root as the
// rules are when it is inside.
func linkTarget(root, path string) string {
	real := followLinks(path, 0)
	if r, err := filepath.EvalSymlinks(root); err == nil && within(r, real) {
		if rel, err := filepath.Rel(r, real); err == nil {
			return filepath.Join(root, rel)
		}
	}
	return real
}

// followLinks is filepath.EvalSymlinks for a file that may not exist yet.
func followLinks(path string, depth int) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	path = filepath.Clean(path)
	dir := filepath.Dir(path)
	if depth > 40 || dir == path {
		return path
	}
	if to, err := os.Readlink(path); err == nil {
		if !filepath.IsAbs(to) {
			to = filepath.Join(dir, to)
		}
		return followLinks(to, depth+1)
	}
	return filepath.Join(followLinks(dir, depth+1), filepath.Base(path))
}

// expandHome replaces a leading ~.
func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return home + p[1:]
		}
	}
	return p
}
