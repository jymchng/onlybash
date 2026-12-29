package runtime

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Which commands change what only the person approves: those of onlybash, and
// those that write the files. A line is taken apart as the shell does, so
// that a commit message, or a project's own .onlybash folder, is no reason to
// ask. A program that puts a name together itself is out of sight: the limit
// on what a command can reach is the sandbox (PRD-060).

var (
	// approvesHooks matches a command that changes what a person approved.
	approvesHooks = lazyregexp.New(`\b(hooks|mcp)['"\\\s]+(approve|deny|revoke)\b|\bplugin['"\\\s]+configure\b|\bonlybash\b.*\s['"]?--?plugin-url\b`)
	// trustsFolder matches a command that trusts a folder, or has OnlyBash write
	// its settings.local.json, which stays trusted then (config.keepTrust).
	trustsFolder = lazyregexp.New(`\bonlybash(\.exe)?['"]?(['"\\\s]+-\S+)*['"\\\s]+(trust\b|config['"\\\s]+(set|unset|add-provider)\b.*\blocal\b|mcp['"\\\s]+add(-json)?\b)`)
	// deletesSession matches a request that deletes a conversation, here or on
	// another host.
	deletesSession = lazyregexp.New(`\brm\b.*\s--?on-host\b|\bx?delete\b.*/v1/sessions/[^/\s'"]+(['"\s]|$)|/v1/sessions/[^/\s'"]+['"\s].*\bx?delete\b`)
	// purges matches a command that deletes what is kept about a project.
	purges = lazyregexp.New(`\bonlybash(\.exe)?['"]?(['"\\\s]+-\S+)*['"\\\s]+purge\b|/v1/purge\b`)
)

// saysApprovals reports whether a text has one of the commands or files in it,
// in whatever language it is.
func saysApprovals(text string) bool {
	lower := strings.ToLower(text)
	if namesApprovals(text) {
		return true
	}
	if len(lower) > longText {
		return strings.Contains(lower, "on-host") || strings.Contains(lower, "/v1/purge") || strings.Contains(lower, "/v1/sessions/") && strings.Contains(lower, "delete")
	}
	return slices.ContainsFunc([]string{"onlybash", "hooks", "mcp", "plugin", "/v1/", "on-host"}, func(s string) bool { return strings.Contains(lower, s) }) &&
		(approvesHooks.MatchString(lower) || trustsFolder.MatchString(lower) || purges.MatchString(lower) || deletesSession.MatchString(lower))
}

// saysHere is saysApprovals without a folder .onlybash that is not the one in
// the home folder.
func saysHere(text string) bool {
	p := strings.ReplaceAll(plainPaths(text), "~/.onlybash", "\x01")
	p = strings.ReplaceAll(p, ".onlybash", ".project")
	return saysApprovals(strings.ReplaceAll(p, "\x01", "~/.onlybash"))
}

// personsCommand reports whether arguments of onlybash are for the person
// alone ("What only you can do" in docs/configuration.md, and `web`).
func personsCommand(args []string) bool {
	var words []string // without options
	for i, a := range args {
		if !strings.HasPrefix(a, "-") && (i == 0 || args[i-1] != "-p" && args[i-1] != "--print") {
			words = append(words, strings.ToLower(a))
		}
	}
	has := func(options ...string) bool {
		return slices.ContainsFunc(args, func(a string) bool {
			name, _, _ := strings.Cut(strings.ToLower(a), "=")
			return slices.Contains(options, name)
		})
	}
	is := func(w []string) bool {
		next := ""
		if len(w) > 1 {
			next = w[1]
		}
		switch w[0] {
		case "web", "trust":
			return true
		case "purge", "import":
			return !has("--dry-run", "-dry-run")
		case "hooks":
			return slices.Contains([]string{"approve", "deny", "revoke"}, next)
		case "mcp":
			return slices.Contains([]string{"approve", "deny", "revoke", "add", "add-json"}, next)
		case "plugin":
			return next == "configure"
		case "config":
			return slices.Contains([]string{"set", "unset", "add-provider"}, next) && strings.Contains(strings.ToLower(strings.Join(args, " ")), "local")
		case "auto-mode":
			return next == "reset"
		case "rm":
			return has("--on-host", "-on-host")
		}
		return false
	}
	if has("--plugin-url", "-plugin-url") { // its digest is a yes to the plugin
		return true
	}
	// The first word may be the value of an option before the command.
	return len(words) > 0 && is(words) || len(words) > 1 && strings.HasPrefix(args[0], "-") && is(words[1:])
}

// approvalPlaces are the folders that OnlyBash's files may be in, in lower
// case with /, as given and with links followed.
type approvalPlaces []string

func findApprovalPlaces() (out approvalPlaces) {
	for _, p := range []string{config.Home(), expandHome("~/.onlybash")} {
		for _, p := range []string{p, followLinks(p, 0)} {
			if p = placeText(p); filepath.IsAbs(p) && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

func placeText(p string) string {
	return strings.ToLower(filepath.ToSlash(filepath.Clean(p)))
}

// What a path is to the approvals.
const (
	apart     = iota
	itsHome   // OnlyBash's folder, with the files in it
	itsRecord // one of the files, the folder with the browsers, or in that
)

// of says what p is, which may have wildcards when open is set.
func (h approvalPlaces) of(p string, open bool) int {
	p = placeText(p)
	most := apart
	for _, home := range h {
		if !open {
			rest, ok := strings.CutPrefix(p, home)
			switch {
			case !ok:
			case rest == "":
				most = max(most, itsHome)
			case rest[0] == '/' && isRecord(strings.Split(rest[1:], "/")):
				return itsRecord
			}
			continue
		}
		want, got := strings.Split(home, "/"), strings.Split(p, "/")
		if len(got) < len(want) || !slices.EqualFunc(got[:len(want)], want, mayMatch) {
			continue
		}
		if rest := got[len(want):]; len(rest) == 0 {
			most = max(most, itsHome)
		} else if isRecord(rest) {
			return itsRecord
		}
	}
	return most
}

// isRecord is for the parts of a path below OnlyBash's folder.
func isRecord(parts []string) bool {
	return mayMatch(parts[0], config.WebFolder) || len(parts) == 1 && slices.ContainsFunc(approvalNames, func(n string) bool { return mayMatch(parts[0], n) })
}

var braced = lazyregexp.New(`\{[^{}/]*\}|\$\w+|[?*+@!]\([^)]*\)`)

// mayMatch reports whether a part of a path can stand for name.
func mayMatch(pattern, name string) bool {
	if pattern == name {
		return true
	}
	if !strings.ContainsAny(pattern, "*?[{$(") {
		return false
	}
	pattern = braced.ReplaceAllString(pattern, "*")
	ok, err := path.Match(strings.ReplaceAll(pattern, "[!", "[^"), name)
	return (ok || err != nil) && (strings.HasPrefix(pattern, ".") || !strings.HasPrefix(name, "."))
}

// approvalPath says what a path is to the approvals, also through a link.
func approvalPath(p, root string) int {
	h := findApprovalPlaces()
	p = absIn(root, expandHome(p))
	if slices.Contains(approvalNames, strings.ToLower(filepath.Base(p))) {
		return itsRecord
	}
	return max(h.of(p, false), h.of(followLinks(p, 0), false))
}

// approvalReader goes through a line.
type approvalReader struct {
	line   string
	places approvalPlaces
	dirs   []string // where the line may be by now
	made   []string // the names of files that it has written
	home   bool     // OnlyBash's folder is spoken of, or entered
}

// commandChangesApprovals reports whether a line does what only the person
// may, or could.
func commandChangesApprovals(line, root string) bool {
	r := approvalReader{line: line, places: findApprovalPlaces(), dirs: []string{root}}
	r.home = strings.Contains(plainPaths(line), "~/.onlybash") || r.places.of(root, false) != apart
	for _, c := range commandsInside(line) {
		if r.changes(c) {
			return true
		}
	}
	return false
}

// withHome fills in the variables with the home folders at the start of t.
func withHome(t string) string {
	for v, to := range map[string]string{"HOME": expandHome("~"), "ONLYBASH_HOME": config.Home(), "ONLYBASH_CONFIG_DIR": config.Home()} {
		for _, v := range []string{"$" + v, "${" + v + "}"} {
			if rest, ok := strings.CutPrefix(t, v); ok && (rest == "" || rest[0] == '/') {
				return to + rest
			}
		}
	}
	return t
}

// kind is what a word is as a path, in the folders the line may be in.
func (r *approvalReader) kind(w shellWord) int {
	texts := []string{w.text}
	for _, sep := range []string{"=", "@", ":"} { // --out=x, of=x, @x, -v x:y
		for rest, ok := w.text, true; ok && len(texts) < 12; {
			var before string
			before, rest, ok = strings.Cut(rest, sep)
			texts = append(texts, before, rest)
		}
	}
	if i := strings.IndexAny(w.text, "/~."); i > 1 && w.text[0] == '-' { // -ox
		texts = append(texts, w.text[i:])
	}
	most := apart
	for _, t := range texts {
		if t == "" {
			continue
		}
		open := w.open && strings.ContainsAny(t, "*?[{$(")
		t = withHome(t)
		if !w.quoted || t != w.text {
			t = expandHome(t)
		}
		if slices.Contains(approvalNames, strings.ToLower(path.Base(filepath.ToSlash(t)))) {
			return itsRecord
		}
		p, abs, ok := nativePath(t)
		if !ok {
			continue
		}
		in := r.dirs
		if abs {
			in = []string{""}
		}
		for _, d := range in {
			full := p
			if !abs {
				full = d + string(filepath.Separator) + p
			}
			most = max(most, r.places.of(full, open))
			if !open && len(full) < 4096 {
				most = max(most, r.places.of(followLinks(full, 0), false))
			}
		}
	}
	return most
}

// unknown reports a word that something else fills in, in a line that has to
// do with OnlyBash's folder.
func (r *approvalReader) unknown(w shellWord) bool {
	return r.home && (w.subst || w.open && strings.Contains(w.text, "$"))
}

func (r *approvalReader) record(w shellWord) bool { return r.kind(w) == itsRecord || r.unknown(w) }
func (r *approvalReader) touches(w shellWord) bool {
	return r.kind(w) != apart || r.unknown(w)
}

// enter follows a cd: into every folder that may be meant.
func (r *approvalReader) enter(args []shellWord) {
	for _, w := range args {
		if len(r.dirs) > 64 {
			return
		}
		if strings.HasPrefix(w.text, "-") || strings.HasPrefix(w.text, "+") {
			continue
		}
		if r.touches(w) { // also a pattern
			r.home = true
			for _, p := range r.places {
				r.dirs = append(r.dirs, p)
				if r.record(w) {
					r.dirs = append(r.dirs, p+"/"+config.WebFolder)
				}
			}
			continue
		}
		t := w.text
		if !w.quoted {
			t = expandHome(t)
		}
		p, abs, ok := nativePath(t)
		for _, d := range slices.Clone(r.dirs) {
			if abs {
				d = ""
			}
			to := followLinks(d+string(filepath.Separator)+p, 0)
			if abs {
				to = followLinks(p, 0)
			}
			if info, err := os.Stat(to); ok && err == nil && info.IsDir() && !slices.Contains(r.dirs, to) {
				r.dirs = append(r.dirs, to)
			}
		}
	}
}

// Programs whose arguments are words, or files that they read. Lists of
// words, not sets, which would be made at each start.
const (
	onlyWords = `echo printf : true false test [ basename dirname export local declare typeset readonly unset set shift return exit read wait sleep`
	// gitWords are the commands of git that run nothing that is in their arguments.
	gitWords = `add commit tag log show diff status notes merge branch push fetch blame grep describe rev-parse rev-list ls-files shortlog reflog cherry-pick revert remote`
	ghWords  = `pr issue release repo search label gist project api run workflow auth browse status`
)

func hasWord(words, w string) bool { return slices.Contains(strings.Fields(words), w) }

// changes looks at one command.
func (r *approvalReader) changes(c simpleCommand) bool {
	for _, d := range c.redirs {
		if !d.write {
			continue
		}
		if r.record(d.target) {
			return true
		}
		r.made = append(r.made, path.Base(d.target.text))
	}
	if len(c.words) == 0 {
		return false
	}
	name, args := programName(c.words[0].text), c.words[1:]
	texts := make([]string, len(args))
	for i, w := range args {
		texts[i] = w.text
	}
	text := c.text
	if c.input != nil {
		text += "\n" + *c.input
	}
	if c.words[0].open { // the program is in a variable
		return r.home || saysHere(r.line) || strings.Contains(strings.ToLower(r.line), "onlybash") && personsCommand(texts)
	}
	if name == "onlybash" {
		return personsCommand(texts) || c.fed && saysHere(r.line)
	}
	_, wraps := wrappers[name]
	_, runs := runnersInside[name]
	use := filePrograms[name]
	if c.fed && !readOnlyPrograms[name] && !hasWord(onlyWords, name) && (r.home || saysHere(r.line)) {
		return true // xargs brings the names
	}
	switch {
	case wraps, name == "env", name == "exec", name == "setsid", name == "eval" && !slices.ContainsFunc(args, func(w shellWord) bool { return w.open }):
		return false // what it runs follows
	case name == "cd", name == "pushd":
		r.enter(args)
		return false
	case hasWord(onlyWords, name):
		return false
	case shellPrograms[name]:
		w, script := shellOperand(args)
		if script && w != nil && !w.open {
			return false // follows, too
		}
		return r.runs(text, args, w == nil)
	case runs, name == "source", name == ".":
		return r.runs(text, args, false)
	case runsOthers[name] && name != "find":
		return r.runs(text, args, !slices.ContainsFunc(args, func(w shellWord) bool { return w.text != "-" }))
	case use != 0, name == "dd":
		return r.files(name, c)
	case name == "tar", name == "bsdtar", name == "unzip", name == "rsync", name == "zip", name == "scp", name == "ditto":
		return r.archives(name, args)
	case name == "cpio", name == "patch", name == "7z", name == "7za", name == "7zz":
		return saysHere(text) || slices.ContainsFunc(args, r.touches) || r.unpacks(name, args) || r.wroteFirst(c.words)
	case name == "curl", name == "wget", name == "aria2c":
		return saysHere(text) || slices.ContainsFunc(args, r.touches) || r.downloads(name, args) || r.wroteFirst(c.words)
	case name == "find":
		return r.finds(args)
	case name == "git":
		return r.git(c, text)
	case name == "gh" && len(args) > 0 && hasWord(ghWords, args[0].text), name == "docker", name == "podman":
		return slices.ContainsFunc(args, r.touches) || name == "gh" && len(args) > 1 && args[1].text == "download" && r.here()
	case (readOnlyPrograms[name] || noContents[name]) && name != "go" && name != "fd":
		return slices.ContainsFunc(outputFiles(c), r.record)
	}
	return saysHere(text) || r.wroteFirst(c.words) || slices.ContainsFunc(args, r.touches)
}

// runs is for a program that runs a text, a file or its input (stdin).
func (r *approvalReader) runs(text string, args []shellWord, stdin bool) bool {
	return saysApprovals(text) || stdin && saysApprovals(r.line) || r.wroteFirst(args) || slices.ContainsFunc(args, r.touches)
}

// wroteFirst reports whether the line runs a file that it has written with
// such a command in it.
func (r *approvalReader) wroteFirst(words []shellWord) bool {
	return slices.ContainsFunc(words, func(w shellWord) bool { return slices.Contains(r.made, path.Base(w.text)) }) && saysApprovals(r.line)
}

// files is for the well-known programs that change files.
func (r *approvalReader) files(name string, c simpleCommand) (yes bool) {
	written := c.words[1:] // what * finds may come by then
	c.words = expandGlobs(c.words, r.dirs)
	links := name == "ln" || name == "cp" && slices.ContainsFunc(c.words[1:], func(w shellWord) bool {
		return w.text == "--link" || w.text == "--symbolic-link" || strings.HasPrefix(w.text, "-") && !strings.HasPrefix(w.text, "--") && strings.ContainsAny(w.text, "ls")
	})
	programFiles(c, func(w shellWord, read, write bool) {
		if write {
			r.made = append(r.made, path.Base(w.text))
		}
		if !write && !links {
			return
		}
		k := r.kind(w)
		// A folder that is made, or whose rights change, is still the same.
		yes = yes || k == itsRecord || r.unknown(w) || k == itsHome && name != "mkdir" && name != "touch" && name != "chmod" && name != "chown"
	})
	if name == "sed" && !yes {
		// A script can write files and run commands.
		return !plainSed(c.words[1:]) && saysHere(c.text)
	}
	return yes || (name == "cp" || name == "mv") && r.copiesAll(name, written)
}

// archives is for the programs that copy whole folders: what they write
// counts, not what they read.
func (r *approvalReader) archives(name string, args []shellWord) bool {
	var operands []shellWord
	into, unpacks, takes, anywhere := []shellWord{{text: ".", quoted: true}}, name == "unzip", false, false
	for i, w := range args {
		short := strings.HasPrefix(w.text, "-") && !strings.HasPrefix(w.text, "--")
		mode := short || i == 0 && !strings.HasPrefix(w.text, "-")
		switch {
		case name == "tar" || name == "bsdtar":
			unpacks = unpacks || mode && strings.Contains(w.text, "x") && !strings.ContainsAny(w.text, "/.") || w.text == "--extract" || w.text == "--get"
			takes = takes || w.text == "--remove-files"
			anywhere = anywhere || w.text == "--absolute-names" || mode && strings.Contains(w.text, "P") && !strings.ContainsAny(w.text, "/.")
			if i > 0 && (args[i-1].text == "--directory" || strings.HasPrefix(args[i-1].text, "-") && !strings.HasPrefix(args[i-1].text, "--") && strings.HasSuffix(args[i-1].text, "C")) {
				into = append(into, w)
			} else if v, ok := strings.CutPrefix(w.text, "--directory="); ok {
				into = append(into, shellWord{text: v, open: w.open})
			} else if short && strings.HasPrefix(w.text, "-C") {
				into = append(into, shellWord{text: w.text[2:], open: w.open})
			}
			// The archive: after a word of options with f.
			if v, ok := strings.CutPrefix(w.text, "--file="); ok {
				operands = append(operands, shellWord{text: v, open: w.open})
			} else if i > 0 && (args[i-1].text == "--file" || !strings.HasPrefix(args[i-1].text, "--") && strings.HasSuffix(args[i-1].text, "f") && (i == 1 || args[i-1].text[0] == '-')) {
				operands = append(operands, w)
			}
		case name == "unzip":
			if i > 0 && args[i-1].text == "-d" {
				into = append(into, w)
			} else if short && strings.HasPrefix(w.text, "-d") {
				into = append(into, shellWord{text: w.text[2:], open: w.open})
			}
		default:
			takes = takes || w.text == "--remove-source-files" || name == "zip" && short && strings.Contains(w.text, "m")
			if !strings.HasPrefix(w.text, "-") {
				operands = append(operands, w)
			}
		}
	}
	if takes && slices.ContainsFunc(args, r.touches) {
		return true
	}
	switch name {
	case "unzip", "tar", "bsdtar":
		if unpacks {
			if len(into) > 1 && !r.here() { // what it names, and not where it stands
				into = into[1:]
			}
			return anywhere || slices.ContainsFunc(into, func(w shellWord) bool { return r.touches(w) || r.above(w) })
		}
		return slices.ContainsFunc(operands, r.record) // it makes the archive
	case "zip":
		return len(operands) > 0 && r.record(operands[0])
	}
	if len(operands) == 0 {
		return false
	}
	to := operands[len(operands)-1]
	return r.touches(to) || r.above(to) && (name == "ditto" || slices.ContainsFunc(operands[:len(operands)-1], func(w shellWord) bool {
		return r.bringsHidden(w) || name == "rsync" && strings.HasSuffix(w.text, "/")
	}))
}

// The programs below put files in a folder whose names are not in the line.
// Where that is OnlyBash's folder, or the one that it is in, they may be the
// approvals. The folder that the session works in does not count for the
// second: whoever works in the home folder is not asked each time.

// here reports whether the line may stand in OnlyBash's folder.
func (r *approvalReader) here() bool {
	return slices.ContainsFunc(r.dirs, func(d string) bool { return r.places.of(d, false) != apart })
}

// above reports whether a word is a folder that OnlyBash's folder is in.
func (r *approvalReader) above(w shellWord) bool {
	t := withHome(w.text)
	if !w.quoted {
		t = expandHome(t)
	}
	p, abs, ok := nativePath(t)
	if !ok || t == "" || len(t) > 4096 {
		return false
	}
	in := r.dirs
	if abs {
		in = []string{""}
	}
	root := placeText(followLinks(r.dirs[0], 0))
	return slices.ContainsFunc(in, func(d string) bool {
		if !abs {
			d += string(filepath.Separator)
		}
		full := placeText(followLinks(d+p, 0))
		return full != root && slices.ContainsFunc(r.places, func(place string) bool {
			return strings.HasPrefix(place, strings.TrimSuffix(full, "/")+"/")
		})
	})
}

// bringsHidden reports whether a copy of w can bring OnlyBash's folder along:
// it is called so, or it stands for all that is in a folder.
func (r *approvalReader) bringsHidden(w shellWord) bool {
	last := w.text[strings.LastIndexAny(strings.TrimRight(w.text, "/"), "/:")+1:]
	last = strings.ToLower(strings.TrimRight(last, "/"))
	return last == "." || slices.ContainsFunc(r.places, func(place string) bool {
		return last == path.Base(place) || w.open && mayMatch(last, path.Base(place))
	})
}

// copiesAll is for cp and mv into a folder that OnlyBash's folder is in.
func (r *approvalReader) copiesAll(name string, args []shellWord) bool {
	var operands []shellWord
	var to *shellWord
	folders, itself := name == "mv", false // -T: to is not a folder to copy into
	for i := 0; i < len(args); i++ {
		w := args[i]
		short := strings.HasPrefix(w.text, "-") && !strings.HasPrefix(w.text, "--")
		switch v, ok := strings.CutPrefix(w.text, "--target-directory="); {
		case ok:
			to = &shellWord{text: v, open: w.open}
		case (w.text == "--target-directory" || short && strings.HasSuffix(w.text, "t")) && i+1 < len(args):
			i++
			to = &args[i]
		case w.text == "--no-target-directory":
			itself = true
		case !strings.HasPrefix(w.text, "-"):
			operands = append(operands, w)
		}
		folders = folders || w.text == "--recursive" || w.text == "--archive" || short && strings.ContainsAny(w.text, "rRa")
		itself = itself || short && strings.Contains(w.text, "T")
	}
	if to == nil && len(operands) > 1 {
		to, operands = &operands[len(operands)-1], operands[:len(operands)-1]
	}
	return to != nil && folders && r.above(*to) && (itself || slices.ContainsFunc(operands, r.bringsHidden))
}

// unpacks is for cpio, patch and 7z.
func (r *approvalReader) unpacks(name string, args []shellWord) bool {
	acts, into := name == "patch", shellWord{text: ".", quoted: true}
	for i, w := range args {
		short := strings.HasPrefix(w.text, "-") && !strings.HasPrefix(w.text, "--")
		option := map[string]string{"cpio": "D", "patch": "d", "7z": "o", "7za": "o", "7zz": "o"}[name]
		switch v, ok := strings.CutPrefix(w.text, "--directory="); {
		case ok:
			into = shellWord{text: v, open: w.open}
		case name != "cpio" && short && strings.HasPrefix(w.text, "-"+option) && len(w.text) > 2:
			into = shellWord{text: w.text[2:], open: w.open}
		case (w.text == "--directory" || short && strings.HasSuffix(w.text, option)) && i+1 < len(args):
			into = args[i+1]
		case name == "cpio" && short && strings.Contains(w.text, "p"):
			acts, into = true, args[len(args)-1]
		}
		acts = acts || name == "cpio" && (short && strings.Contains(w.text, "i") || w.text == "--extract") || strings.HasPrefix(name, "7z") && i == 0 && (w.text == "x" || w.text == "e")
	}
	return acts && (r.here() || r.above(into))
}

// downloads is for the programs that take the name of a file from the address
// or the answer.
func (r *approvalReader) downloads(name string, args []shellWord) bool {
	names, all := name != "curl", false
	for _, w := range args {
		short := strings.HasPrefix(w.text, "-") && !strings.HasPrefix(w.text, "--")
		names = names || strings.HasPrefix(w.text, "--remote-") || short && strings.ContainsAny(w.text, "OJ")
		all = all || name == "wget" && (short && strings.ContainsAny(w.text, "rmx") || w.text == "--recursive" || w.text == "--mirror" || w.text == "--force-directories")
	}
	if !names {
		return false
	}
	return r.here() || all && (r.above(shellWord{text: ".", quoted: true}) || slices.ContainsFunc(args, r.above))
}

// finds is for find: what it runs follows by itself, without the names of
// the files.
func (r *approvalReader) finds(args []shellWord) bool {
	acts := false
	for i, w := range args {
		switch w.text {
		case "-delete", "-fprint", "-fprintf", "-fprint0", "-fls":
			acts = true
		case "-exec", "-execdir", "-ok", "-okdir":
			acts = acts || i+1 >= len(args) || !readOnlyPrograms[programName(args[i+1].text)]
		}
	}
	return acts && (r.home || slices.ContainsFunc(args, r.touches))
}

// git changes files where it works, and runs what some of its options say.
func (r *approvalReader) git(c simpleCommand, text string) bool {
	args, in := c.words[1:], slices.Clone(r.dirs)
	home := false // it works in a folder that OnlyBash's folder is in
	for len(args) > 0 && strings.HasPrefix(args[0].text, "-") {
		if args[0].text == "-c" || strings.HasPrefix(args[0].text, "--config-env") || strings.HasPrefix(args[0].text, "--exec-path=") {
			return saysHere(text)
		}
		if len(args) > 1 && (args[0].text == "-C" || args[0].text == "--work-tree") && r.above(args[1]) || strings.HasPrefix(args[0].text, "--work-tree=") && r.above(shellWord{text: args[0].text[len("--work-tree="):], open: args[0].open}) {
			home = true
		}
		one := len(args) == 1 || args[0].text != "-C" && args[0].text != "--git-dir" && args[0].text != "--work-tree" && args[0].text != "--namespace"
		for _, w := range args[:min(2, len(args))] {
			if (!one || strings.Contains(w.text, "=")) && r.touches(w) {
				in = append(in, r.places...)
			}
		}
		args = args[1:]
		if !one {
			args = args[1:]
		}
	}
	if len(args) == 0 {
		return false
	}
	if !hasWord(gitWords, args[0].text) && saysHere(text) || slices.ContainsFunc(outputFiles(c), r.record) {
		return true
	}
	// Those that put other files in the place of those there.
	switch args[0].text {
	case "checkout", "switch", "restore", "reset", "clean", "pull", "merge", "rebase", "stash", "apply", "am", "cherry-pick", "revert", "rm", "mv", "read-tree", "checkout-index":
		return home || r.above(shellWord{text: ".", quoted: true}) || slices.ContainsFunc(in, func(d string) bool { return r.places.of(d, false) != apart }) || slices.ContainsFunc(args[1:], r.record)
	case "clone", "init", "worktree", "archive", "bundle":
		return args[0].text != "bundle" && r.here() || slices.ContainsFunc(args[1:], r.touches)
	}
	return false
}
