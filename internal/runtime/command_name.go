package runtime

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/lazyregexp"
	hostshell "github.com/jymchng/onlybash/internal/shell"
)

// This file decides whether a command's name leads to the program it is known
// as (card #266): a script of the project called ls is not ls.

var assignment = lazyregexp.New(`^([A-Za-z_][A-Za-z0-9_]*\+?)=(.*)$`)

var printfCount = lazyregexp.New(`%[-+ #0-9.*$'hlLjzt]*n`)

var variableName = lazyregexp.New(`^[A-Za-z_][A-Za-z0-9_]*$`)

// plainValue is a value every shell reads as itself.
var plainValue = lazyregexp.New(`^[A-Za-z0-9_.,:/@%+-]*$`)

// safeVariables change how a command shows things, or what go builds for, but
// not which programs run. Any other variable may, as in Claude Code.
var safeVariables = map[string]bool{
	"LANG": true, "LANGUAGE": true, "TZ": true, "TERM": true, "COLORTERM": true, "COLUMNS": true, "LINES": true,
	"NO_COLOR": true, "FORCE_COLOR": true, "CLICOLOR": true, "CLICOLOR_FORCE": true, "LS_COLORS": true,
	"GREP_COLOR": true, "GREP_COLORS": true, "BLOCKSIZE": true, "POSIXLY_CORRECT": true, "CI": true, "NODE_ENV": true,
	"GIT_OPTIONAL_LOCKS": true, "GIT_TERMINAL_PROMPT": true,
	"GOOS": true, "GOARCH": true, "GOARM": true, "GOAMD64": true, "CGO_ENABLED": true, "GO111MODULE": true,
}

// unquoted is a value without the one pair of quotes around it.
func unquoted(v string) string {
	if n := len(v); n > 1 && (v[0] == '"' || v[0] == '\'') && v[n-1] == v[0] {
		return v[1 : n-1]
	}
	return v
}

func safeAssignment(name, value string) bool {
	value = unquoted(value)
	switch name {
	case "PAGER", "GIT_PAGER", "MANPAGER":
		return value == "" || value == "cat"
	}
	return (safeVariables[name] || strings.HasPrefix(name, "LC_")) && plainValue.MatchString(value)
}

// splitAssignments separates the VAR=value words before a command that may
// change what it runs from the words of the command. Safe ones are left out.
// clear is false when a value has quotes that may hold the next words too.
func splitAssignments(seg string) (unsafe, words []string, clear bool) {
	words, clear = shellFields(seg), true
	for len(words) > 0 {
		m := assignment.FindStringSubmatch(words[0])
		if m == nil {
			break
		}
		if !safeAssignment(m[1], m[2]) {
			unsafe = append(unsafe, words[0])
			clear = clear && !strings.ContainsAny(unquoted(m[2]), "'\"\\`")
		}
		words = words[1:]
	}
	return unsafe, words, clear
}

// programWords are the words of a command that runs the program it is named
// after, the name without its folder; nil when it may run something else.
func programWords(seg, root string) []string {
	unsafe, f, _ := splitAssignments(seg)
	if len(unsafe) > 0 || len(f) == 0 || definesFunction(seg) || !leadsToProgram(f[0], root) {
		return nil
	}
	f[0] = filepath.Base(f[0])
	return f
}

// definesFunction reports "name () …", after which name is that function.
func definesFunction(seg string) bool {
	f := shellFields(strings.ReplaceAll(seg, "\\\n", ""))
	return len(f) > 0 && strings.Contains(f[0], "(") || len(f) > 1 && strings.HasPrefix(f[1], "(")
}

// shellBuiltins are the read-only programs every shell has in itself.
var shellBuiltins = map[string]bool{
	"echo": true, "printf": true, "pwd": true, "true": true, "false": true, "test": true, "[": true, "type": true,
}

// leadsToProgram reports whether a command's first word, as the shell finds
// it, is a program outside the project. A path counts only when the plain
// name leads to the same file. A name that leads nowhere runs nothing.
func leadsToProgram(word, root string) bool {
	name := filepath.Base(word)
	if word == name && shellBuiltins[name] {
		return true
	}
	found, ok := findProgram(name, root)
	if !ok || found != "" && inFolder(found, root) || found == "" && ofPlugin(name) {
		return false
	}
	if word == name {
		return true
	}
	if found == "" || !filepath.IsAbs(word) || inFolder(word, root) {
		return false
	}
	a, errA := os.Stat(word)
	b, errB := os.Stat(found)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

// pluginBins are the folders of plugins that a run has put on the PATH of its
// commands, of every conversation. A program there is no program of the system,
// however it is called.
var pluginBins sync.Map

func notePluginBins(dirs []string) {
	for _, d := range dirs {
		pluginBins.Store(d, true)
	}
}

func ofPlugin(name string) (is bool) {
	pluginBins.Range(func(dir, _ any) bool {
		is = programIn(dir.(string), name) != ""
		return !is
	})
	return is
}

// findProgram is where the PATH commands get leads for name, or "". It is
// not ok when a folder relative to the current one comes first.
func findProgram(name, root string) (path string, ok bool) {
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if hostshell.IsCmd(hostshell.Path()) { // cmd.exe looks in the current folder first
		dirs = append([]string{root}, dirs...)
	}
	for _, d := range dirs {
		if !filepath.IsAbs(d) {
			return "", false
		}
		if p := programIn(d, name); p != "" {
			return p, true
		}
	}
	return "", true
}

// programIn is the program that name leads to in one folder, or "".
func programIn(dir, name string) string {
	exts := []string{""}
	if goruntime.GOOS == "windows" {
		exts = []string{"", ".exe", ".com", ".bat", ".cmd"}
	}
	for _, x := range exts {
		p := filepath.Join(dir, name+x)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && (goruntime.GOOS == "windows" || st.Mode()&0o111 != 0) {
			return p
		}
	}
	return ""
}

// inFolder reports whether a file is in folder, by its path as written or by
// where its links lead. With the whole disk as the project nothing is.
func inFolder(file, folder string) bool {
	folder = filepath.Clean(folder)
	if folder == "." || filepath.Dir(folder) == folder {
		return false
	}
	want, wantErr := os.Stat(folder)
	paths := []string{file}
	if real, err := filepath.EvalSymlinks(file); err == nil {
		paths = append(paths, real)
	}
	for _, p := range paths {
		for d := filepath.Dir(filepath.Clean(p)); ; d = filepath.Dir(d) {
			if d == folder {
				return true
			}
			if st, err := os.Stat(d); err == nil && wantErr == nil && os.SameFile(st, want) {
				return true
			}
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	return false
}

// shellFields splits at the blanks a shell splits at. To strings.Fields a
// no-break space is one too, and to the shell it is a part of a name.
//
//go:noinline
func shellFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' })
}

// changesVariable reports a ${…} that is more than a name. Bash can set a
// variable there and run what is in one: ${X:=…}, ${X@P}.
func changesVariable(s string) bool {
	for {
		_, rest, ok := strings.Cut(s, "${")
		if !ok {
			return false
		}
		name, after, ok := strings.Cut(rest, "}")
		if !ok || !variableName.MatchString(name) {
			return true
		}
		s = after
	}
}

// setsByName reports a printf that may set a variable (bash's -v), or a
// redirection that does ({name}>file). Either could be PATH.
func setsByName(f []string) bool {
	for _, w := range f {
		if strings.Contains(w, "}>") || strings.Contains(w, "}<") {
			return true
		}
	}
	if f[0] != "printf" || len(f) < 2 {
		return false
	}
	w := f[1]
	if strings.ContainsAny(w[:1], "$*?[{") || strings.HasPrefix(w, "''") || strings.HasPrefix(w, `""`) {
		return true
	}
	w = strings.NewReplacer(`"`, "", "'", "", `\`, "").Replace(w)
	return strings.HasPrefix(w, "-") && w != "--" || countsInto(strings.Join(f[1:], " "))
}

// countsInto reports a printf whose format has %n: bash sets the variable
// it is given to the number of characters so far, which can be PATH.
func countsInto(args string) bool {
	words, ok := readArguments(args)
	if ok && len(words) > 0 && words[0].text == "--" {
		words = words[1:]
	}
	if !ok || len(words) == 0 {
		return !ok
	}
	format := words[0]
	return printfCount.MatchString(strings.ReplaceAll(format.text, "%%", "")) || len(words) > 1 && format.expands
}

var (
	lookupWords = lazyregexp.New(`^(alias|hash|enable)\b|^(export|declare|typeset|readonly|local|read|unset)\b.*\b(PATH|LD_\w+|DYLD_\w+|IFS|BASH_ENV|ENV|HOME|XDG_CONFIG_HOME|GIT_\w+|\w*PAGER|LESS\w*|GO\w+)\b`)
	appendsPath = lazyregexp.New(`\bPATH="?\$(PATH|\{PATH\}):`)
)

// changesLookup reports whether a part of a line can change what the names
// after it run. An approval of such a part does not make them read-only.
func changesLookup(parts []commandPart) bool {
	for _, p := range parts {
		s := appendsPath.ReplaceAllString(joinLines(p.text), "")
		if f := shellFields(s); definesFunction(p.text) || lookupWords.MatchString(s) || len(f) > 0 && setsByName(f) {
			return true
		}
	}
	return false
}
