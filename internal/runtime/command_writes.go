package runtime

import (
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

// An allow rule or a "don't ask again" answer is about a command, not about
// the files its redirections (and tee) write: "Bash(go test:*)" must not let
// the agent write ~/.bashrc (card #194, after Claude Code's Redirections).
// A target needs approval of its own unless the mode lets the agent change
// that file anyway, an Edit or Write allow rule names it, or the rule is
// for exactly this line.

// The same reading serves auto mode, which stops a line that writes outside
// the project or a protected file, and accept-edits mode, which runs one that
// only changes files of the project (card #232).

// commandWrite is one file a line writes.
type commandWrite struct {
	name  string   // as written
	text  string   // the same, kept when the shell changes it
	paths []string // where it may be, absolute; none when nobody can tell
	read  bool     // only read
	arg   bool     // an argument of a program such as cp
	shell bool     // in a folder only the shell knows, on Windows
}

// Which files of a line count.
type fileScope int

const (
	redirected fileScope = iota // of redirections and tee
	written                     // and those that well-known programs change, where known
	named                       // and those cp reads; what is not known counts
)

// commandWrites are the files that a line writes. Without a file behind them
// are /dev/null and descriptors.
func commandWrites(line, root string, scope fileScope) []commandWrite {
	cmds := readCommands(line)
	dirs, lost := foldersOf(cmds, root)
	var out []commandWrite
	add := func(w shellWord, read, arg bool) {
		p := w.text
		if !w.open && slices.Contains([]string{"/dev/null", "/dev/stdout", "/dev/stderr"}, p) {
			return
		}
		if !w.quoted {
			p = expandHome(p)
		}
		p, abs, ok := nativePath(p)
		cw := commandWrite{name: w.text, text: w.text, read: read, arg: arg}
		switch {
		case w.open || p == "" || !ok || !w.quoted && strings.HasPrefix(p, "~"):
			cw.name = ""
			cw.shell = !w.open && !ok && strings.HasPrefix(p, "/")
		case abs:
			cw.paths = withTarget(root, p)
		case lost:
		default:
			for _, d := range dirs {
				// Not cleaned: after a link, .. is above the link's target.
				cw.paths = append(cw.paths, withTarget(root, d+string(filepath.Separator)+p)...)
			}
		}
		out = append(out, cw)
	}
	for _, c := range cmds {
		for _, r := range c.redirs {
			if r.write {
				add(r.target, false, false)
			}
		}
		if len(c.words) == 0 {
			continue
		}
		tee := filepath.Base(c.words[0].text) == "tee"
		if !tee && scope == redirected {
			continue
		}
		if !tee {
			c.words = expandGlobs(c.words, dirs)
		}
		cp := filepath.Base(c.words[0].text) == "cp"
		programFiles(c, func(w shellWord, read, write bool) {
			if write || scope == named && cp {
				add(w, !write, !tee)
			}
		})
	}
	return out
}

// maxGlobbed bounds the files looked at for one word.
const maxGlobbed = 1000

// expandGlobs puts the files that * and ? stand for in the place of the word,
// as the shell will. What it cannot tell stays open.
func expandGlobs(words []shellWord, dirs []string) []shellWord {
	var out []shellWord
	for _, w := range words {
		p := w.text
		if !w.quoted {
			p = expandHome(p)
		}
		first := strings.IndexAny(p, "*?")
		if !w.open || w.subst || first < 0 || strings.ContainsAny(p, "$[{\\") || strings.Contains(p, "..") {
			out = append(out, w)
			continue
		}
		in, before := dirs, ""
		if filepath.IsAbs(p) {
			cut := strings.LastIndexByte(p[:first], '/') + 1
			before, p = p[:cut], p[cut:]
			in = []string{before}
		}
		found := map[string]bool{}
		known := len(in) > 0
		for _, dir := range in {
			files, err := fs.Glob(os.DirFS(dir), path.Clean(p))
			known = known && err == nil && fs.ValidPath(path.Clean(p)) && len(files) <= maxGlobbed
			for _, f := range files {
				found[before+f] = true
			}
		}
		if !known {
			out = append(out, w)
			continue
		}
		if len(found) == 0 {
			found[before+p] = true // the shell leaves the word as it is
		}
		for _, f := range slices.Sorted(maps.Keys(found)) {
			out = append(out, shellWord{text: f, start: w.start, quoted: true})
		}
	}
	return out
}

// foldersOf are the folders a line may be in when it writes: root, and where
// its one cd leads. lost is set when that is not certain.
func foldersOf(cmds []simpleCommand, root string) (dirs []string, lost bool) {
	dirs = []string{root}
	for _, c := range cmds {
		if len(c.words) == 0 {
			continue
		}
		switch filepath.Base(c.words[0].text) {
		case "pushd", "popd":
			return nil, true
		case "cd":
			if len(dirs) > 1 || len(c.words) != 2 || c.words[1].open || strings.HasPrefix(c.words[1].text, "-") {
				return nil, true
			}
			to := c.words[1].text
			if !c.words[1].quoted {
				to = expandHome(to)
			}
			to, abs, ok := nativePath(to)
			if !ok {
				return nil, true
			}
			if !abs {
				to = root + string(filepath.Separator) + to
			}
			dirs = append(dirs, to)
		}
	}
	return dirs, false
}

// nativePath is a path of the shell as the system writes it, and whether it
// is absolute. ok is false for one that only the shell can place: on
// Windows, Git Bash's /tmp or a drive's own folder (C:x).
func nativePath(p string) (_ string, abs, ok bool) {
	if goruntime.GOOS == "windows" && !filepath.IsAbs(p) {
		if len(p) > 2 && p[0] == '/' && p[2] == '/' { // /c/x
			return p[1:2] + ":" + p[2:], true, true
		}
		return p, false, !strings.HasPrefix(p, "/") && !strings.Contains(p, ":")
	}
	return p, filepath.IsAbs(p), true
}

// blockedWrites are the files a line writes without approval, in words for
// the prompt: nil when there are none.
func blockedWrites(cfg *Config, line string) *writesBlocked {
	mode := effectiveMode(cfg)
	if mode == core.PermBypass || !strings.Contains(line, ">") && !strings.Contains(line, "tee") {
		return nil
	}
	return blockedFiles(cfg, mode, line, redirected)
}

// writesElsewhere are the files a line writes that auto mode does not let the
// agent change.
func writesElsewhere(cfg *Config, line, workspace string) *writesBlocked {
	return blockedFiles(&Config{Workspace: workspace, ExtraDirs: cfg.ExtraDirs, Rules: cfg.Rules}, core.PermAuto, line, written)
}

// blockedFiles are the files of a line that mode does not let the agent
// change unasked.
func blockedFiles(cfg *Config, mode core.PermissionMode, line string, scope fileScope) *writesBlocked {
	b := &writesBlocked{names: map[string][]string{}}
	for _, w := range commandWrites(line, cfg.Workspace, scope) {
		why := ""
		if len(w.paths) == 0 {
			why = whyUnknown
			if w.arg && protectedPath(w.text) {
				why = whyProtected
			} else if w.shell {
				why = whyOutside // Git Bash's own folders, such as /tmp
			} else if w.arg && scope != named {
				continue // cp x "$D" is ordinary work; the sandbox is the limit
			}
		}
		for _, p := range w.paths {
			if y := whyNotWrite(cfg, mode, p); why == "" || y == whyProtected || y == whyOutside && why == whyMode {
				why = y
			}
		}
		if why == "" || w.read && why == whyProtected {
			continue
		}
		if why == whyUnknown && w.name != "" {
			why = whyFolder
		}
		b.unknown = b.unknown || len(w.paths) == 0
		b.protected = b.protected || why == whyProtected
		// cp a b also counts as b/a, which need not be said.
		if name := visibleCommand(w.text); !slices.ContainsFunc(b.names[why], func(n string) bool { return n == name || strings.HasPrefix(name, strings.TrimSuffix(n, "/")+"/") }) {
			b.names[why] = append(b.names[why], name)
		}
	}
	if len(b.names) == 0 {
		return nil
	}
	return b
}

type writesBlocked struct {
	names              map[string][]string // by reason
	unknown, protected bool
}

const (
	whyOutside   = "outside the project"
	whyProtected = "a protected file"
	whyMode      = "this mode asks before files change"
	whyFolder    = "in a folder that is not known before it runs"
	whyUnknown   = "a file whose name is not known before it runs"
)

// text is why an allowed command is asked about.
func (b *writesBlocked) text() string {
	return "The command is allowed, but not writing to " + b.list() + "."
}

func (b *writesBlocked) list() string {
	var out []string
	for _, why := range []string{whyOutside, whyProtected, whyFolder, whyMode} {
		if n := b.names[why]; len(n) > 0 {
			out = append(out, strings.Join(n, ", ")+" ("+why+")")
		}
	}
	if len(b.names[whyUnknown]) > 0 {
		out = append(out, whyUnknown)
	}
	return strings.Join(out, " and ")
}

// parts is list for a client: the files of each reason, and its code.
func (b *writesBlocked) parts() []map[string]string {
	var out []map[string]string
	for _, w := range [][2]string{{whyOutside, "outside"}, {whyProtected, "protected"}, {whyFolder, "folder_unknown"}, {whyMode, "mode"}} {
		if n := b.names[w[0]]; len(n) > 0 {
			out = append(out, map[string]string{"why": w[1], "files": truncateRunes(strings.Join(n, ", "), hookTextMax)})
		}
	}
	if len(b.names[whyUnknown]) > 0 {
		out = append(out, map[string]string{"why": "name_unknown"})
	}
	return out
}

// whyNotWrite says why the agent may not write the file p unasked, or "".
func whyNotWrite(cfg *Config, mode core.PermissionMode, p string) string {
	inside, rel := false, p
	for _, dir := range append([]string{cfg.Workspace}, cfg.ExtraDirs...) {
		if dir == "" || inside {
			continue
		}
		real := followLinks(dir, 0)
		// p may be a third spelling of a path in dir.
		for _, x := range [][2]string{{dir, p}, {real, p}, {real, followLinks(p, 0)}} {
			if within(x[0], x[1]) && !inside {
				inside = true
				rel, _ = filepath.Rel(x[0], x[1])
			}
		}
	}
	if protectedPath(rel) || inside && protectedFiles[strings.ToLower(filepath.Base(p))] {
		return whyProtected
	}
	if d, rule := cfg.Rules.decide("write", p, cfg.Workspace); d == ruleAllow && (inside || strings.Contains(rule, "(")) {
		return ""
	}
	switch {
	case !inside:
		return whyOutside
	case mode == core.PermAcceptEdits || mode == core.PermAuto:
		return ""
	}
	return whyMode
}

// allowsLine reports whether an allow rule is for exactly this command line,
// or for every command.
func (r *PermissionRules) allowsLine(line string) bool {
	return r != nil && slices.ContainsFunc(r.allowsNow(line), func(rule string) bool {
		name, spec, _ := strings.Cut(strings.TrimSpace(rule), "(")
		spec = strings.TrimSuffix(spec, ")")
		return strings.TrimSpace(name) == "Bash" && (spec == "" || spec == "*" || !strings.Contains(spec, "*") && spec == strings.TrimSpace(line))
	})
}

// protectedPath reports whether a file holds what a repository, an editor, a
// shell or OnlyBash runs or obeys. The list is Claude Code's, with
// OnlyBash's own folder. rel is the path in the project when it is there.
func protectedPath(rel string) bool {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/")
	if len(parts) > 3 && parts[0] == ".onlybash" && parts[1] == "worktrees" {
		parts = parts[3:] // a working copy that OnlyBash made
	}
	for i, p := range parts {
		if protectedFolders[p] || p == "git" && i > 0 && parts[i-1] == ".config" {
			return true
		}
	}
	return protectedFiles[parts[len(parts)-1]]
}

var (
	protectedFolders = set(".git .onlybash .claude .vscode .idea .husky .cargo .devcontainer .yarn .mvn")
	protectedFiles   = set(`.gitconfig .gitmodules
		.bashrc .bash_profile .bash_login .bash_aliases .bash_logout .zshrc .zprofile .zshenv .zlogin .zlogout .profile .envrc
		.npmrc .yarnrc .yarnrc.yml .pnp.cjs .pnp.loader.mjs .pnpmfile.cjs bunfig.toml .bunfig.toml
		.bazelrc .bazelversion .bazeliskrc
		.pre-commit-config.yaml lefthook.yml lefthook.yaml .lefthook.yml .lefthook.yaml
		gradle-wrapper.properties maven-wrapper.properties
		.devcontainer.json .ripgreprc pyrightconfig.json .mcp.json .claude.json`)
)

// changesOwnFiles reports whether a line only reads, writes files of the
// project with redirections, and changes them with the commands Claude Code
// runs in accept-edits mode. Anything this reader could get wrong is not.
func changesOwnFiles(cfg *Config, line string) bool {
	r := newCommandReader(line)
	if r.odd || len(r.cmds) == 0 {
		return false
	}
	cd, git := false, false
	for _, c := range r.cmds {
		if c.nested || c.loaded || !changesOnlyNamed(c, cfg.Workspace) {
			return false
		}
		if len(c.words) > 0 {
			cd, git = cd || c.words[0].text == "cd", git || filepath.Base(c.words[0].text) == "git"
		}
	}
	if cd {
		dirs, lost := foldersOf(r.cmds, cfg.Workspace)
		if lost || git { // git runs what the folder's repository configures
			return false
		}
		for _, d := range dirs {
			for _, p := range withTarget(cfg.Workspace, d) {
				if whyNotWrite(cfg, core.PermAcceptEdits, filepath.Join(p, "x")) != "" {
					return false
				}
			}
		}
	}
	return blockedFiles(cfg, core.PermAcceptEdits, line, named) == nil
}

// fileOptions are the options of the file commands that do not name a file
// or make links.
var fileOptions = map[string]string{"mkdir": "pv", "rm": "rRfdiIv", "rmdir": "pv", "mv": "finuv", "cp": "abdfinpPrRuvxT"}

// changesOnlyNamed reports whether a command changes no file but those in its
// redirections and, for a file command, its arguments. root is the project:
// a script of it called cp is not cp.
func changesOnlyNamed(c simpleCommand, root string) bool {
	if len(c.words) == 0 {
		return true // > file
	}
	name, args := c.words[0].text, c.words[1:]
	if c.words[0].open || setsByName(shellFields(c.text)) {
		return false
	}
	if name == "cd" {
		return true // the caller looks where
	}
	if name = filepath.Base(name); name == "cd" || !leadsToProgram(c.words[0].text, root) {
		return false
	}
	switch name {
	case "touch":
		return !c.prefixed && len(args) > 0 && !slices.ContainsFunc(args, func(w shellWord) bool {
			return w.open || strings.HasPrefix(w.text, "-")
		})
	case "sed":
		return plainSed(args)
	case "awk":
		if slices.ContainsFunc(args, func(w shellWord) bool { return strings.ContainsAny(w.text, ">|") }) {
			return false
		}
	}
	if known, ok := fileOptions[name]; ok {
		for _, w := range args {
			if w.text == "--" {
				break
			}
			if len(w.text) > 1 && w.text[0] == '-' && strings.Trim(w.text[1:], known) != "" {
				return false
			}
		}
		return len(args) > 0
	}
	given, ok := readArguments(joinLines(c.text))
	return ok && len(given) > 0 && len(outputFiles(c)) == 0 && readOnlyPrograms[name] && readOnlyArguments(name, given[1:])
}

// plainSed reports whether sed gets only scripts that substitute, delete or
// print: others can write files (w) and run commands (e).
func plainSed(args []shellWord) bool {
	scripts, first := 0, true
	for i := 0; i < len(args); i++ {
		switch w := args[i]; {
		case w.text == "" && i > 0 && args[i-1].text == "-i": // on macOS
		case w.text == "-e":
			if i++; i == len(args) || args[i].open || !plainSedScript(args[i].text) {
				return false
			}
			scripts, first = scripts+1, false
		case strings.HasPrefix(w.text, "-"):
			suffix, inPlace := strings.CutPrefix(w.text, "-i")
			if inPlace && suffix != "" && (suffix[0] != '.' || strings.ContainsAny(suffix, `/\*`)) || w.open {
				return false
			}
			if !inPlace && w.text != "-n" && w.text != "-E" && w.text != "-r" {
				return false
			}
		case first:
			if w.open || !plainSedScript(w.text) {
				return false
			}
			scripts, first = scripts+1, false
		}
	}
	return scripts > 0
}

func plainSedScript(s string) bool {
	s = strings.TrimLeft(s, "0123456789,$")
	if s == "d" || s == "p" {
		return true
	}
	if len(s) < 2 || s[0] != 's' || strings.IndexByte("/|#,:@", s[1]) < 0 || strings.Contains(s, "\n") {
		return false
	}
	delim, parts := s[1], 1
	for i := 2; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case delim:
			if parts++; parts == 3 {
				return strings.Trim(s[i+1:], "gIip0123456789") == ""
			}
		}
	}
	return false
}
