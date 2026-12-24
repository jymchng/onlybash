package rmcheck

import (
	"path"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
)

// unknown stands for a value that is not known, and the others for quoted
// characters that would mean something unquoted.
const (
	unknown  = "\x02"
	notStar  = "\x03"
	notBrace = "\x04"
	notTilde = "\x05"
)

var masks = strings.NewReplacer("*", notStar, "?", notStar, "[", notStar, "{", notBrace, "}", notBrace, ",", notBrace)

// topLevel are the usual folders at the root of a disk.
var topLevel = []string{"applications", "bin", "boot", "dev", "etc", "home", "lib", "lib32", "lib64", "library", "media", "mnt", "opt",
	"private", "proc", "program files", "program files (x86)", "programdata", "root", "run", "sbin", "srv", "sys", "system", "tmp",
	"users", "usr", "var", "volumes", "windows"}

// spell writes a value as a path. Quoted wildcards are masked, and what is
// not known is marked.
func (c *checker) spell(v []piece) string {
	var b calls.Builder
	for i, p := range v {
		switch {
		case p.kind == lit && p.quoted:
			s := masks.Replace(p.text)
			if i == 0 && strings.HasPrefix(s, "~") {
				s = notTilde + s[1:]
			}
			b.WriteString(s)
		case p.kind == lit && b.Len() == 0:
			b.WriteString(c.tilde(p.text, i == len(v)-1))
		case p.kind == lit:
			b.WriteString(p.text)
		case p.kind == dir || p.kind == vari && p.text == "PWD" || p.kind == sub && printsDir(p.text):
			b.WriteString(c.dir)
		case p.kind == vari && p.text == "HOME" && c.home != "":
			b.WriteString(c.home)
		default:
			b.WriteString(unknown)
		}
	}
	return b.String()
}

// tilde replaces a leading ~, ~+ or the person's own ~name.
func (c *checker) tilde(s string, whole bool) string {
	user, rest, slash := strings.Cut(s, "/")
	if !strings.HasPrefix(user, "~") || !slash && !whole {
		return s
	}
	if slash {
		rest = "/" + rest
	}
	switch user = user[1:]; {
	case user == "" || c.home != "" && user == path.Base(c.home):
		return c.home + rest
	case user == "+":
		return c.dir + rest
	case user == "-":
		return unknown + rest
	case user == "root":
		return "/root" + rest
	}
	return s
}

func (c *checker) remove(name string, args []word, st *state) {
	recursive, options := false, true
	var targets []word
	for _, w := range args {
		s, ok := w.literal()
		switch {
		case ok && options && s == "--":
			options = false
		case ok && options && strings.HasPrefix(s, "--"):
			recursive = recursive || len(s) > 3 && strings.HasPrefix("--recursive", s)
		case ok && options && len(s) > 1 && s[0] == '-':
			recursive = recursive || name == "rm" && strings.ContainsAny(s, "rR")
		default:
			targets = append(targets, w)
		}
	}
	for _, w := range targets {
		for _, v := range c.expand(w, st) {
			if why := c.target(v, w.raw, recursive, st); why != "" {
				c.flag("Dangerous " + name + " operation " + why)
				return
			}
		}
	}
}

// target says why removing v is critical, or "".
func (c *checker) target(v []piece, raw string, recursive bool, st *state) string {
	v = slices.DeleteFunc(slices.Clone(v), func(p piece) bool { return p.kind == lit && p.text == "" })
	if len(v) == 0 {
		return ""
	}
	if text, ok := (word{pieces: v}).literal(); ok {
		if strings.Trim(text, `\`) == "" {
			return "on critical path: " + raw + " (Git Bash reads a lone backslash as the root of the drive)"
		}
		if low := strings.ReplaceAll(strings.ToLower(text), `\`, "/"); strings.HasPrefix(low, "//?/volume{") || strings.HasPrefix(low, "//./volume{") {
			return "on " + raw + ": the path does not say which drive it is on"
		}
	}
	isSub := func(p piece) bool { return p.kind == sub }
	if recursive && !slices.ContainsFunc(v, func(p piece) bool { return !isSub(p) }) {
		return "on " + raw + ": what the command inside prints is not known before it runs. Run that command first, then remove the paths it prints by name"
	}
	if why := c.paths(c.spell(v), recursive, st); why != "" {
		return why
	}
	// ~/$(cmd): what is left when it prints nothing.
	cut := v
	for len(cut) > 0 && isSub(cut[len(cut)-1]) && !printsDir(cut[len(cut)-1].text) {
		cut = cut[:len(cut)-1]
	}
	if len(cut) > 0 && len(cut) < len(v) {
		if why := c.paths(c.spell(cut), recursive, st); why != "" {
			return why + " (when the command at its end prints nothing)"
		}
	}
	// "$DIR"/* and "$DIR/usr": what is left when the variable is empty.
	empty := func(p piece) bool { return (p.kind == vari || p.kind == sub && !printsDir(p.text)) && !p.guarded }
	rest := cut
	for len(rest) > 0 && empty(rest[0]) {
		rest = rest[1:]
	}
	if len(rest) == 0 || len(rest) == len(cut) {
		return ""
	}
	s := c.spell(rest)
	if !strings.HasPrefix(s, "/") {
		return ""
	}
	for _, s := range braces(s) {
		base, _, _ := unglob(s)
		base = path.Clean("/" + base)
		if name := strings.TrimPrefix(base, "/"); base == "/" || slices.Contains(topLevel, strings.ToLower(name)) {
			return "on " + raw + ": when the variable is empty this removes " + base +
				`. Write "${NAME:?}", which stops the command instead, or the path itself`
		}
	}
	return ""
}

// paths judges a path as spelled, for every folder the command may be in.
func (c *checker) paths(s string, recursive bool, st *state) string {
	for _, s := range braces(s) {
		s = canon(s, c.env.GOOS)
		base, globs, slash := unglob(s)
		abs := strings.HasPrefix(s, "/")
		if strings.HasPrefix(base, unknown) {
			if globs > 1 || globs == 1 && slash {
				return cannotTell(s)
			}
			continue
		}
		var all []string
		switch {
		case abs:
			all = []string{path.Clean("/" + base)}
		default:
			for _, d := range st.dirs {
				if d != "" {
					all = append(all, path.Join(d, base))
				} else if b := path.Clean(base); b == "." || b == ".." || strings.HasPrefix(b, "../") && strings.Trim(b, "./") == "" {
					return "on " + show(s) + ": the folder it runs in is not known"
				}
			}
		}
		for _, p := range all {
			if why := c.critical(p, globs > 0, recursive); why != "" {
				return why
			}
		}
		if globs > 1 || globs == 1 && (slash || !abs && st.moved) {
			return cannotTell(s)
		}
	}
	return ""
}

func cannotTell(s string) string {
	return "on " + show(s) + ": which folders it reaches is not known before it runs. Name them"
}

var shown = strings.NewReplacer(unknown, "…", notStar, "*", notBrace, "{", notTilde, "~")

//go:noinline
func show(s string) string { return shown.Replace(s) }

// critical says why the folder p, or with globbed what is in it, may not go.
func (c *checker) critical(p string, globbed, recursive bool) string {
	same := func(a, b string) bool {
		return a == b || (c.env.GOOS == "windows" || c.env.GOOS == "darwin") && strings.EqualFold(a, b)
	}
	holds := func(dir string) bool { // p is dir or above it
		if dir == "" {
			return false
		}
		for d := dir; ; d = path.Dir(d) {
			if same(p, d) {
				return true
			}
			if d == "/" || d == "." {
				return false
			}
		}
	}
	yes := "on critical path: " + show(p)
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	switch {
	case p == "/" || len(segs) == 1, holds(c.home), holds(c.dir):
		return yes
	case globbed && slices.ContainsFunc(c.extra, holds):
		return yes
	case c.env.GOOS == "windows" && len(segs[0]) == 1 && len(segs) == 2: // C:\Windows
		return yes
	case c.env.GOOS == "windows" && same(path.Dir(p), path.Dir(c.home)) && shortName(path.Base(p), path.Base(c.home)):
		return yes
	}
	if !c.env.MountedOff && c.env.GOOS != "windows" && (globbed || recursive) && mounted(segs) {
		return "on mounted drive path: " + show(p)
	}
	return ""
}

// shortName reports whether short may be the 8.3 name of long: LONGNA~1.
func shortName(short, long string) bool {
	head, n, ok := strings.Cut(strings.ToLower(short), "~")
	long = strings.NewReplacer(" ", "", ".", "").Replace(strings.ToLower(long))
	return ok && head != "" && n != "" && strings.Trim(n, "0123456789") == "" && strings.HasPrefix(long, head)
}

// mounted reports whether a path is a mounted drive or directly in one.
func mounted(segs []string) bool {
	n := len(segs)
	switch segs[0] {
	case "Volumes":
		return n == 2 || n == 3
	case "media":
		return n >= 2 && n <= 4
	case "mnt":
		return n == 2 || n == 3 && len(segs[1]) == 1
	case "System":
		return n >= 2 && n <= 4 && segs[1] == "Volumes"
	case "run":
		return n >= 2 && n <= 5 && segs[1] == "media"
	}
	return false
}

// canon spells a Windows path as Git Bash does, C:\x as /c/x; elsewhere it
// changes nothing.
func canon(p, goos string) string {
	if goos != "windows" {
		return p
	}
	p = strings.ReplaceAll(p, `\`, "/")
	for _, prefix := range []string{"//?/", "//./"} {
		p = strings.TrimPrefix(p, prefix)
	}
	for _, host := range []string{"//localhost/", "//127.0.0.1/"} {
		if len(p) > len(host)+1 && strings.EqualFold(p[:len(host)], host) && p[len(host)+1] == '$' {
			p = p[len(host):len(host)+1] + ":" + p[len(host)+2:]
		}
	}
	if len(p) >= 2 && p[1] == ':' && nameByte(p[0], true) {
		p = "/" + strings.ToLower(p[:1]) + "/" + strings.TrimLeft(p[2:], "/")
	}
	if len(p) >= 2 && p[0] == '/' && (len(p) == 2 || p[2] == '/') {
		p = "/" + strings.ToLower(p[1:2]) + p[2:]
	}
	if len(p) == 3 && p[2] == '/' {
		p = p[:2]
	}
	return p
}

// everything are the patterns that mean all of a folder.
var everything = []string{"*", "**", ".*", "?*", "*?", "..?*", ".??*", ".[!.]*", ".[^.]*"}

// unglob takes the patterns that mean everything off the end of a path:
// how many there were, and whether a slash followed.
func unglob(s string) (base string, globs int, slash bool) {
	t := strings.TrimRight(s, "/")
	slash = t != s
	for {
		i := strings.LastIndexByte(t, '/')
		if !slices.Contains(everything, t[i+1:]) {
			break
		}
		globs++
		t = strings.TrimRight(t[:i+1], "/")
		if t == "" {
			break
		}
	}
	if t == "" && strings.HasPrefix(s, "/") {
		t = "/"
	}
	return t, globs, slash
}

// braces expands {a,b}.
func braces(s string) []string {
	out := []string{s}
	for i := 0; i < len(out) && len(out) < maxValues && len(s) < 1<<14; {
		s := out[i]
		shut := strings.IndexByte(s, '}')
		if shut < 0 {
			i++
			continue
		}
		open := strings.LastIndexByte(s[:shut], '{')
		if open < 0 || !strings.Contains(s[open:shut], ",") {
			// Not one: keep the text, and look at what follows.
			out[i] = s[:shut] + notBrace + s[shut+1:]
			continue
		}
		var next []string
		for _, part := range strings.Split(s[open+1:shut], ",") {
			next = append(next, s[:open]+part+s[shut+1:])
		}
		out = slices.Replace(out, i, i+1, next...)
	}
	return out
}
