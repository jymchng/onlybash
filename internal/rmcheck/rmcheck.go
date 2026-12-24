// Package rmcheck finds the rm and rmdir commands that would delete the
// home folder, the disk or the folder a run works in, after Claude Code's
// "critical paths" (PRD-075). It reads the command's text and runs nothing.
//
// It can miss a command: a script, another program that deletes, a variable
// set elsewhere. It is a net for mistakes and does not replace a sandbox.
package rmcheck

import (
	"path"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
)

// Env is where a command runs.
type Env struct {
	Dir   string   // the working folder, absolute
	Home  string   // the person's home folder
	Extra []string // other folders the run may work in
	GOOS  string
	// MountedOff leaves mounted drives (/mnt/c, /Volumes/USB) out.
	MountedOff bool
}

const (
	maxDepth  = 12      // commands inside commands
	maxValues = 64      // values followed for one word
	maxSteps  = 5000    // commands looked at
	maxPieces = 64      // parts of one value
	maxBytes  = 4 << 20 // text read, what is nested counted again
)

// Check says why command is a critical-path removal, or "".
func Check(command string, env Env) string {
	if !mentionsRemoval(command) {
		return ""
	}
	c := &checker{env: env, home: canon(env.Home, env.GOOS), dir: canon(env.Dir, env.GOOS)}
	for _, d := range env.Extra {
		c.extra = append(c.extra, canon(d, env.GOOS))
	}
	c.script(command, &state{dirs: []string{c.dir}, vars: map[string][][]piece{}, exported: map[string]bool{}}, 0)
	if c.why == "" && c.unread {
		return "Dangerous rm operation not ruled out: the shell may read this command differently than it was parsed"
	}
	return c.why
}

// mentionsRemoval is a quick no for nearly every command: is there a word
// rm or rmdir, however it is quoted?
func mentionsRemoval(s string) bool {
	s = strings.NewReplacer("\\\n", "", `\`, "", `'`, "", `"`, "").Replace(strings.ToLower(s))
	letter := func(i int) bool { return i >= 0 && i < len(s) && nameByte(s[i], false) }
	for i := 0; ; i += 2 {
		n := strings.Index(s[i:], "rm")
		if n < 0 {
			return false
		}
		i += n
		end := i + 2
		if strings.HasPrefix(s[end:], "dir") {
			end += 3
		}
		if !letter(i-1) && !letter(end) {
			return true
		}
	}
}

type checker struct {
	env       Env
	home, dir string
	extra     []string
	why       string
	unread    bool
	steps     int
	read      int // bytes
}

// state is what is known at one point of a script.
type state struct {
	vars     map[string][][]piece // the values a variable may have
	exported map[string]bool
	dirs     []string // the folders it may be in; "" is one not known
	moved    bool     // a cd came before
	stack    [][]string
}

//go:noinline
func (s *state) clone() *state {
	n := &state{vars: map[string][][]piece{}, exported: map[string]bool{}, dirs: slices.Clone(s.dirs), moved: s.moved}
	for k, v := range s.vars {
		n.vars[k] = v
	}
	for k := range s.exported {
		n.exported[k] = true
	}
	return n
}

func (c *checker) flag(why string) {
	if c.why == "" {
		c.why = why
	}
}

func (c *checker) script(src string, st *state, depth int) {
	if c.read += len(src); depth > maxDepth || c.read > maxBytes {
		c.unread = true
		return
	}
	l := &lexer{s: src}
	l.emit = func(cmd command) {
		if c.steps++; c.steps > maxSteps {
			c.unread, l.bad = true, true
			return
		}
		for _, s := range cmd.subs {
			c.script(s, st.clone(), depth+1)
		}
		dirs := st.dirs
		c.command(cmd.words, cmd.docs, st, nil, depth)
		for _, d := range cmd.docs {
			if !d.quoted { // $(…) in its text runs
				in := &lexer{s: `"` + strings.ReplaceAll(d.body, `"`, `\"`) + `"`}
				in.read()
				for _, s := range in.cur.subs {
					c.script(s, st.clone(), depth+1)
				}
			}
		}
		switch cmd.sep {
		case "(":
			st.stack = append(st.stack, st.dirs)
		case ")":
			if n := len(st.stack); n > 0 {
				st.dirs, st.stack = st.stack[n-1], st.stack[:n-1]
			}
		case "&&":
		default: // a cd that may have failed
			if !slices.Equal(dirs, st.dirs) {
				st.dirs = capped(append(slices.Clone(dirs), st.dirs...))
			}
		}
	}
	l.run()
	if l.bad {
		c.unread = true
	}
}

func capped[T any](v []T) []T { return v[:min(len(v), maxValues)] }

var (
	reserved = []string{"if", "then", "elif", "else", "while", "until", "do", "!", "{", "}", "fi", "done", "esac", "time"}
	shells   = []string{"sh", "bash", "zsh", "dash", "ksh", "mksh", "ash"}
	// wrappers run the command among their arguments.
	wrappers = []string{"sudo", "doas", "env", "command", "builtin", "exec", "nohup", "nice", "ionice", "timeout", "gtimeout",
		"stdbuf", "setsid", "xargs", "busybox", "caffeinate", "chronic", "time", "strace", "watch", "parallel", "coproc"}
	declares = []string{"export", "declare", "local", "readonly", "typeset"}
)

func programName(w word) string {
	s, ok := w.literal()
	if !ok {
		return ""
	}
	s = strings.ToLower(s[strings.LastIndexAny(s, `/\`)+1:])
	return strings.TrimSuffix(s, ".exe")
}

// assignment splits NAME=value.
func assignment(w word) (name string, value word, ok bool) {
	if len(w.pieces) == 0 || w.pieces[0].kind != lit || w.pieces[0].quoted {
		return "", word{}, false
	}
	first := w.pieces[0].text
	name, rest, ok := strings.Cut(first, "=")
	name = strings.TrimSuffix(name, "+")
	if !ok || name == "" {
		return "", word{}, false
	}
	for i := range len(name) {
		if !nameByte(name[i], i == 0) {
			return "", word{}, false
		}
	}
	var p []piece
	if rest != "" {
		p = append(p, piece{text: rest})
	}
	return name, word{pieces: append(p, w.pieces[1:]...), raw: w.raw[min(len(w.raw), len(first)-len(rest)):]}, true
}

// assign records what a variable may hold: one more value, since the
// earlier one may still be there (if, loops, a command that failed).
func (c *checker) assign(st *state, name string, w word) {
	for _, v := range c.expand(w, st) {
		out := make([]piece, 0, len(v))
		for _, p := range v {
			if p.kind == sub {
				p = piece{kind: vari} // may be empty, and is not the word itself
				if len(v) == 1 && printsDir(v[0].text) {
					p = piece{kind: dir}
				}
			} else if p.kind == vari && p.text == name {
				p.text = ""
			}
			out = append(out, p)
		}
		if len(st.vars[name]) < maxValues {
			st.vars[name] = append(slices.Clone(st.vars[name]), out)
		}
	}
}

// printsDir reports whether a command prints the folder it runs in or one
// above it.
func printsDir(script string) bool {
	f := strings.Fields(script[strings.LastIndexAny(script, ";&|\n")+1:])
	if len(f) == 0 {
		return false
	}
	switch f[0] {
	case "pwd":
		return true
	case "git":
		return slices.Contains(f, "--show-toplevel")
	case "realpath", "readlink":
		return f[len(f)-1] == "."
	case "dirname":
		return len(f) > 1
	}
	return false
}

func (c *checker) command(words []word, docs []*heredoc, st *state, env map[string]word, depth int) {
	for len(words) > 0 {
		s, ok := words[0].literal()
		if !ok || !slices.Contains(reserved, s) {
			break
		}
		words = words[1:]
	}
	if env == nil {
		env = map[string]word{}
	}
	var names []string
	for len(words) > 0 {
		n, v, ok := assignment(words[0])
		if !ok {
			break
		}
		if _, again := env[n]; again { // an array's elements
			c.assign(st, n, v)
		}
		names, env[n], words = append(names, n), v, words[1:]
	}
	if len(words) == 0 {
		for _, n := range names {
			c.assign(st, n, env[n])
		}
		return
	}
	name, args := programName(words[0]), words[1:]
	switch {
	case (name == "for" || name == "select") && len(args) > 0:
		v, _ := args[0].literal()
		if len(args) > 1 && args[1].raw == "in" {
			for _, w := range args[2:] {
				c.assign(st, v, w)
			}
		}
	case slices.Contains(declares, name):
		for _, w := range args {
			n, v, ok := assignment(w)
			if ok {
				c.assign(st, n, v)
			} else {
				n, _ = w.literal()
			}
			if name == "export" {
				st.exported[n] = true
			}
		}
	case name == "set":
		if len(args) > 1 && args[0].raw == "--" {
			c.positional(st, args[1:], st)
		}
	case name == "cd" || name == "pushd":
		c.cd(args, st)
	case name == "rm" || name == "rmdir":
		c.remove(name, args, st)
	case name == "eval":
		var b calls.Builder
		for _, w := range args {
			b.WriteString(c.text(w, st) + " ")
		}
		c.script(b.String(), st, depth+1)
	case name == "trap":
		if len(args) > 1 {
			c.script(c.text(args[0], st), st.clone(), depth+1)
		}
	case slices.Contains(shells, name):
		c.shell(args, docs, st, env, depth)
	case name == "find" || name == "fd":
		for i := 0; i < len(args); i++ {
			switch args[i].raw {
			case "-exec", "-execdir", "-ok", "-okdir", "-x", "-X", "--exec", "--exec-batch":
				end := i + 1
				for end < len(args) {
					if s, _ := args[end].literal(); s == ";" || s == "+" {
						break
					}
					end++
				}
				c.command(args[i+1:end], nil, st, nil, depth)
				i = end
			}
		}
	case slices.Contains(wrappers, name):
		for i, w := range args {
			if n, v, ok := assignment(w); ok {
				env[n] = v
				continue
			}
			n := programName(w)
			if n == "rm" || n == "rmdir" || n == "eval" || n == "find" || slices.Contains(shells, n) || slices.Contains(wrappers, n) {
				c.command(args[i:], docs, st, env, depth)
				return
			}
		}
	}
}

// expand puts in what is known of a word's variables: every value it may
// have.
func (c *checker) expand(w word, st *state) [][]piece {
	out := [][]piece{nil}
	for _, p := range w.pieces {
		values := [][]piece{{p}}
		if p.kind == vari {
			known, ok := st.vars[p.text]
			switch {
			case ok && p.text != "":
				values = nil
				for _, v := range known {
					if len(v) == 0 && len(p.or) > 0 {
						v = p.or
					}
					if p.guarded {
						if len(v) == 0 || len(v) == 1 && v[0].kind == lit && v[0].text == "" {
							continue // the shell stops there
						}
						if len(v) == 1 {
							g := v[0]
							g.guarded = true
							v = []piece{g}
						}
					}
					values = append(values, v)
				}
			case len(p.or) > 0:
				values = [][]piece{p.or, {{kind: vari, guarded: true}}}
			}
		}
		var next [][]piece
		for _, o := range out {
			for _, v := range values {
				if len(next) == maxValues {
					break
				}
				if len(o)+len(v) > maxPieces { // A=$B$B; B=$A$A; …
					o, v = nil, []piece{{kind: vari}}
				}
				next = append(next, append(slices.Clone(o), v...))
			}
		}
		out = next
	}
	return out
}

// text is a word as the shell it is given to sees it.
func (c *checker) text(w word, st *state) string {
	values := c.expand(w, st)
	if len(values) == 0 {
		return ""
	}
	var b calls.Builder
	for _, p := range values[len(values)-1] {
		switch {
		case p.kind == lit:
			b.WriteString(p.text)
		case p.kind == dir:
			b.WriteString("$(pwd)")
		case p.kind == sub:
			b.WriteString("$(:)")
		case p.guarded:
			b.WriteString("${outer_:?}")
		case p.text == "HOME" || p.text == "PWD":
			b.WriteString("${" + p.text + "}")
		default:
			b.WriteString("${outer_}") // nothing gives this one a value
		}
	}
	return b.String()
}

func (c *checker) positional(st *state, args []word, from *state) {
	for i, w := range args {
		values := c.expand(w, from)
		if i < 9 {
			st.vars[string(rune('1'+i))] = values
		}
		for _, n := range []string{"@", "*"} {
			st.vars[n] = capped(append(slices.Clone(st.vars[n]), values...))
		}
	}
}

// shell follows sh -c 'script' name args…, and a script on standard input.
func (c *checker) shell(args []word, docs []*heredoc, st *state, env map[string]word, depth int) {
	in := &state{vars: map[string][][]piece{}, exported: map[string]bool{}, dirs: slices.Clone(st.dirs), moved: st.moved}
	for n := range st.exported {
		if v, ok := st.vars[n]; ok {
			in.vars[n], in.exported[n] = v, true
		}
	}
	for n, w := range env {
		in.vars[n], in.exported[n] = c.expand(w, st), true
	}
	run := func(src string) {
		was := c.unread
		c.unread = false
		c.script(src, in, depth+1)
		if c.unread && mentionsRemoval(src) {
			c.flag("this shell -c script runs rm and could not be checked")
		}
		c.unread = was
	}
	for i := 0; i < len(args); i++ {
		s, ok := args[i].literal()
		if !ok || len(s) < 2 || s[0] != '-' && s[0] != '+' {
			break // a script file
		}
		if s == "-o" || s == "+o" || s == "-O" || s == "+O" || s == "--rcfile" || s == "--init-file" {
			i++
			continue
		}
		if s[1] == '-' || !strings.Contains(s, "c") {
			continue
		}
		for i++; i < len(args); i++ { // options may follow -c
			if s, ok := args[i].literal(); !ok || !strings.HasPrefix(s, "-") {
				break
			}
		}
		if i < len(args) {
			if i+2 <= len(args)-1 {
				c.positional(in, args[i+2:], st)
			}
			run(c.text(args[i], st))
		}
		return
	}
	for _, d := range docs {
		run(d.body)
	}
}

func (c *checker) cd(args []word, st *state) {
	st.moved = true
	for len(args) > 0 {
		if s, ok := args[0].literal(); !ok || len(s) < 2 || s[0] != '-' {
			break
		}
		args = args[1:]
	}
	var next []string
	add := func(d string) {
		if !slices.Contains(next, d) {
			next = append(next, d)
		}
	}
	if len(args) == 0 {
		st.dirs = []string{c.home}
		return
	}
	for _, v := range c.expand(args[0], st) {
		s := c.spell(v)
		if strings.Contains(s, unknown) || s == "-" || s == "" {
			add("")
			continue
		}
		s = canon(s, c.env.GOOS)
		for _, d := range st.dirs {
			switch {
			case strings.HasPrefix(s, "/"):
				add(path.Clean(s))
			case d == "":
				add("")
			default:
				add(path.Join(d, s))
			}
		}
	}
	st.dirs = capped(next)
}
