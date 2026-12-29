package runtime

// What stands behind make check, npm run lint or python3 report.py. While a
// plan is made the judge has to say whether such a call changes something, and
// of its name alone it cannot: a lint script with --fix reads like one that
// only looks. So it is shown the recipe or the script, as data that can
// forbid and never vouch for itself.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

const (
	scriptBytes     = 6 << 10 // of one script
	scriptsBytes    = 12 << 10
	scriptFileBytes = 128 << 10 // a larger file is not read
	maxScripts      = 12
	maxScriptDepth  = 4
	maxScriptSteps  = 200 // commands that are followed
)

type judgedScripts struct {
	Shown []judgedScript `json:"shown,omitempty"`
	// NotShown are calls whose script could not be read, or not all of it.
	NotShown []string `json:"not_shown,omitempty"`
}

type judgedScript struct {
	Runs string `json:"run_by"`
	File string `json:"file"`
	Text string `json:"text"`
}

// scriptReader collects the scripts of one line.
type scriptReader struct {
	cfg  *Config
	out  judgedScripts
	seen map[string]bool
	left int
	step int
	// byName: only what the line itself names is looked at, and no script.
	byName      bool
	packagesRun []judgedPackage
	elsewhere   string // what may have changed where packages come from
}

// scriptsOf are the scripts of the project that a command runs; nil when it
// runs none.
func scriptsOf(cfg *Config, line string) *judgedScripts {
	s, _ := behindCall(cfg, line, true)
	return s
}

// behindCall is what a command runs by a name: scripts of the project, when
// they are wanted, and programs from packages.
func behindCall(cfg *Config, line string, scripts bool) (*judgedScripts, []judgedPackage) {
	r := &scriptReader{cfg: cfg, seen: map[string]bool{}, left: scriptsBytes, byName: !scripts}
	r.line(line, cfg.Workspace, 0)
	if len(r.out.Shown)+len(r.out.NotShown) == 0 {
		return nil, r.packagesRun
	}
	return &r.out, r.packagesRun
}

func (r *scriptReader) missing(call string) {
	if call = truncateBytes(call, 200); !r.byName && !slices.Contains(r.out.NotShown, call) && len(r.out.NotShown) < maxScripts {
		r.out.NotShown = append(r.out.NotShown, call)
	}
}

// show reports whether the script is new, so that it is followed once.
func (r *scriptReader) show(call, file, text string) bool {
	key := file + "\n" + text
	if r.byName || r.seen[key] {
		return false
	}
	r.seen[key] = true
	if r.left <= 0 || len(r.out.Shown) == maxScripts {
		r.missing(call)
		return false
	}
	if rel, err := filepath.Rel(r.cfg.Workspace, file); err == nil {
		file = filepath.ToSlash(rel)
	}
	cut := cutForJudge(strings.TrimSpace(text), min(scriptBytes, r.left))
	r.left -= len(cut)
	r.out.Shown = append(r.out.Shown, judgedScript{Runs: truncateBytes(call, 200), File: file, Text: cut})
	return true
}

// read is the text of a file of the project. Others are not read: nor is one
// that a rule or the keys' protection keeps from the model.
func (r *scriptReader) read(path string) (string, bool) { return r.readUpTo(path, scriptFileBytes) }

func (r *scriptReader) readUpTo(path string, most int64) (string, bool) {
	if strings.HasPrefix(filepath.Base(path), ".env") {
		return "", false // mostly secrets
	}
	for _, p := range withTarget(r.cfg.Workspace, path) {
		if !within(r.cfg.Workspace, p) || within(config.Home(), p) || r.cfg.Rules.refusesRead(p, r.cfg.Workspace) != "" || checkHostFile(r.cfg, p, false) != nil {
			return "", false
		}
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > most {
		return "", false
	}
	b, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		return "", false
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n"), true
}

// line follows every command of a line that starts in dir. An empty dir is one
// that is not known.
func (r *scriptReader) line(line, dir string, depth int) {
	if depth > maxScriptDepth {
		r.missing(line)
		return
	}
	dirs := []string{dir}
	for _, c := range readCommands(line) {
		if len(c.words) == 0 {
			r.sourceSet(c)
			continue
		}
		if programName(c.words[0].text) == "cd" {
			to := ""
			if len(c.words) == 2 && !c.words[1].open && !strings.HasPrefix(c.words[1].text, "-") {
				to = fromFolder(dirs[len(dirs)-1], c.words[1].text)
			}
			if strings.Contains(line, "(") || strings.Contains(line, "||") {
				dirs = append(dirs, to) // it may be in either
			} else {
				dirs = []string{to}
			}
			continue
		}
		if r.step++; r.step > maxScriptSteps {
			r.missing(line)
			return
		}
		for _, d := range dirs {
			r.command(c, d, depth)
		}
	}
}

// fromFolder is a path of a command that runs in dir, "" if dir is not known.
func fromFolder(dir, path string) string {
	path, abs, ok := nativePath(expandHome(path))
	switch {
	case !ok || dir == "" && !abs:
		return ""
	case abs:
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}

// runsScripts are programs that run what a file of the project names, in a
// form that is not read here.
var runsScripts = set("just task rake invoke nox tox doit mage earthly")

// packageRunners run the scripts of package.json by name.
var packageRunners = set("npm pnpm yarn bun")

// scriptPrograms run a file, with their options that take the next word.
var scriptPrograms = map[string]string{
	"sh": " -o -O ", "bash": " -o -O --rcfile --init-file ", "zsh": " -o ", "dash": " -o ", "ksh": " -o ", "source": "", ".": "",
	"python": " -W -X ", "node": " -r --require --import --loader ", "bun": "", "deno": "", "ruby": " -I -r ", "perl": " -I ", "php": " -d ", "lua": " -l ",
	"tsx": "", "ts-node": " -P --project ",
}

func (r *scriptReader) command(c simpleCommand, dir string, depth int) {
	name, args := programName(c.words[0].text), c.words[1:]
	call := strings.TrimSpace(c.text)
	r.packageFrom(c, call, dir)
	switch {
	case name == "make" || name == "gmake":
		r.make(call, args, dir, depth)
		return
	case packageRunners[name]:
		if r.packages(call, name, args, dir, depth) {
			return
		}
	case name == "composer" && len(args) > 1 && (args[0].text == "run" || args[0].text == "run-script"):
		r.script(call, args[1].text, dir, "composer.json", "scripts", depth)
		return
	case name == "deno" && len(args) > 1 && args[0].text == "task":
		r.script(call, args[1].text, dir, "deno.json", "tasks", depth)
		return
	case name == "run-s" || name == "run-p" || name == "npm-run-all":
		for _, w := range args {
			if !strings.HasPrefix(w.text, "-") {
				r.script(name+" "+w.text, w.text, dir, "package.json", "scripts", depth)
			}
		}
		return
	case runsScripts[name]:
		r.missing(call)
		return
	case (name == "uv" || name == "poetry" || name == "pipenv" || name == "pdm") && len(args) > 1 && args[0].text == "run",
		name == "bundle" && len(args) > 1 && args[0].text == "exec":
		if rest := args[1:]; !strings.HasPrefix(rest[0].text, "-") {
			r.command(simpleCommand{text: textOf(rest), words: rest, redirs: c.redirs, input: c.input}, dir, depth)
		} else {
			r.missing(call)
		}
		return
	}
	if name == "env" { // named with its folder, else it is no longer there
		rest := slices.Clone(args)
		for len(rest) > 0 && (strings.HasPrefix(rest[0].text, "-") || strings.Contains(rest[0].text, "=")) {
			rest = rest[1:]
		}
		if len(rest) > 0 {
			sets := slices.DeleteFunc(slices.Clone(args[:len(args)-len(rest)]), func(w shellWord) bool { return strings.HasPrefix(w.text, "-") })
			r.command(simpleCommand{text: textOf(rest), words: rest, redirs: c.redirs, input: c.input, sets: sets}, dir, depth)
		}
		return
	}
	if strings.HasPrefix(name, "python") {
		name = "python"
	}
	if takes, ok := scriptPrograms[name]; ok {
		r.interpreter(call, name, takes, c, dir, depth)
		return
	}
	if w := c.words[0]; strings.Contains(w.text, "/") && !w.open {
		if path := fromFolder(dir, w.text); path == "" {
			r.missing(call)
		} else if within(r.cfg.Workspace, path) {
			r.file(call, path, dir, depth, false)
		}
	}
}

// interpreter follows python3 report.py and sh -c 'make check'.
func (r *scriptReader) interpreter(call, name, takes string, c simpleCommand, dir string, depth int) {
	args := c.words[1:]
	for i := 0; i < len(args); i++ {
		w := args[i]
		switch {
		case (name == "bun" || name == "deno") && i == 0 && w.text == "run":
		case strings.Contains(takes, " "+w.text+" "):
			i++
		case runsText[name] && strings.HasPrefix(w.text, "-") && !strings.HasPrefix(w.text, "--") && strings.Contains(w.text, "c"):
			if i+1 < len(args) {
				r.line(args[i+1].text, dir, depth+1)
			}
			return
		case strings.HasPrefix(w.text, "-") && w.text != "-":
			if slices.Contains([]string{"-c", "-m", "-e", "-E", "-p", "--eval", "--print", "--test", "--check", "--version", "-V", "--help"}, w.text) ||
				(name == "perl" || name == "ruby") && !strings.HasPrefix(w.text, "--") && strings.Contains(w.text, "e") {
				return // the call says itself what it runs
			}
		case w.text == "-":
			return
		default:
			path := fromFolder(dir, w.text)
			if (name == "bun" || name == "deno") && filepath.Ext(w.text) == "" {
				return // a command of its own, such as bun test
			}
			if w.open || path == "" {
				r.missing(call)
				return
			}
			if name != "source" && name != "." || isShell(path, "") {
				r.file(call, path, dir, depth, runsText[name])
			}
			return
		}
	}
	if c.input != nil {
		if runsText[name] {
			r.line(*c.input, dir, depth+1)
		}
		return
	}
	for _, in := range c.redirs {
		if path := fromFolder(dir, in.target.text); in.read && path != "" && !in.target.open {
			r.file(call, path, dir, depth, runsText[name])
		}
	}
}

// isShell reports a shell script by its name or its first line.
func isShell(path, text string) bool {
	first, _, _ := strings.Cut(text, "\n")
	return filepath.Ext(path) == ".sh" || filepath.Ext(path) == ".bash" || strings.HasPrefix(first, "#!") && strings.Contains(first, "sh")
}

// notOurs are folders of installed packages, and scripts that only start a
// known build tool: too long to be shown, and the same everywhere.
var notOurs = set("node_modules .venv venv vendor gradlew mvnw")

// file shows a script, and what a shell script runs in turn.
func (r *scriptReader) file(call, path, dir string, depth int, shell bool) {
	if rel, err := filepath.Rel(r.cfg.Workspace, path); err == nil && slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), func(s string) bool { return notOurs[s] }) {
		return
	}
	text, ok := r.read(path)
	if !ok {
		r.missing(call)
		return
	}
	if r.show(call, path, text) && (shell || isShell(path, text)) {
		r.line(text, dir, depth+1)
	}
}

// packages follows npm run lint, npm test, yarn lint and the like. False is
// for a call of the program itself, such as npm ls.
func (r *scriptReader) packages(call, name string, args []shellWord, dir string, depth int) bool {
	var words []string
	other := false // a script of other packages, which are not looked up
	for i := 0; i < len(args) && args[i].text != "--"; i++ {
		w, value, joined := strings.Cut(args[i].text, "=")
		switch {
		case w == "--prefix" || w == "-C" || w == "--dir" || w == "--cwd":
			if !joined {
				if i++; i < len(args) {
					value = args[i].text
				}
			}
			dir = fromFolder(dir, value)
		case w == "-w" || w == "--workspace" || w == "--filter" || w == "-F" || w == "--workspaces" || w == "-ws" || w == "-r" || w == "--recursive":
			other = true
		case !strings.HasPrefix(w, "-"):
			words = append(words, args[i].text)
		}
	}
	if len(words) == 0 {
		return false
	}
	first, script := words[0], ""
	switch {
	case first == "workspace" || first == "workspaces":
		script, other = first, true
	case first == "run" || first == "run-script":
		if len(words) == 1 {
			return true // lists them
		}
		if script = words[1]; name == "bun" && filepath.Ext(script) != "" {
			return false // a file
		}
	case name == "bun" && first == "test": // its own test runner
		return false
	case first == "test" || first == "t" || first == "start" || first == "stop" || first == "restart":
		if script = first; first == "t" {
			script = "test"
		}
	case name == "npm":
		return false
	default: // yarn lint: a script, if there is one of that name
		if _, _, ok := r.lookup(dir, "package.json", "scripts", first); !ok {
			return false
		}
		script = first
	}
	if other {
		r.missing(call)
		return true
	}
	r.script(call, script, dir, "package.json", "scripts", depth)
	return true
}

// script shows one script of package.json, with those that run before and
// after it.
func (r *scriptReader) script(call, name, dir, file, field string, depth int) {
	path, scripts, ok := r.lookup(dir, file, field, name)
	if !ok {
		r.missing(call)
		return
	}
	for _, n := range []string{"pre" + name, name, "post" + name} {
		lines := scripts[n]
		if len(lines) == 0 {
			continue
		}
		text := strings.Join(lines, "\n")
		if r.show(call, path, n+": "+text) {
			for _, l := range lines {
				r.line(l, filepath.Dir(path), depth+1)
			}
		}
	}
}

// lookup finds the script in the nearest file of that name, from dir up to
// the project's folder.
func (r *scriptReader) lookup(dir, file, field, name string) (path string, scripts map[string][]string, ok bool) {
	for d := dir; d != "" && within(r.cfg.Workspace, d); d = filepath.Dir(d) {
		path = filepath.Join(d, file)
		if _, err := os.Lstat(path); err != nil {
			continue
		}
		text, read := r.read(path)
		all := map[string]json.RawMessage{}
		if !read || json.Unmarshal([]byte(text), &all) != nil {
			return path, nil, false
		}
		raw := map[string]json.RawMessage{}
		_ = json.Unmarshal(all[field], &raw)
		scripts = map[string][]string{}
		for n, v := range raw {
			var one string
			var more []string
			if json.Unmarshal(v, &one) == nil {
				more = []string{one}
			} else if json.Unmarshal(v, &more) != nil {
				more = nil
			}
			scripts[n] = more
		}
		return path, scripts, len(scripts[name]) > 0
	}
	return "", nil, false
}

var (
	makeAssigns  = lazyregexp.New(`^ *(?:(?:export|override|private) +)*([A-Za-z0-9_.-]+) *(?:::?:?|\?|\+|!)?=`)
	makeDefines  = lazyregexp.New(`^ *(?:override +|export +)*define +([A-Za-z0-9_.-]+)`)
	makeUses     = lazyregexp.New(`\$(?:[({](?:call +)?([A-Za-z0-9_.-]+)|([A-Za-z]))`)
	makeIncludes = lazyregexp.New(`^ *(?:-include|sinclude|include)\s`)
	makeIfs      = lazyregexp.New(`^ *(?:ifn?eq|ifn?def|else|endif)\b`)
	makeSelf     = lazyregexp.New(`\$[({]MAKE[)}]`)
)

type makeRule struct {
	targets, needs []string
	text           string
	recipe         []string
}

type makefile struct {
	rules  []*makeRule
	vars   map[string]string // the lines that set each
	always []string          // lines that run something when the file is read
	first  string
	// partial is set when rules may stand elsewhere, or in another form.
	partial bool
}

// readMakefile knows rules, recipes and variables. Both branches of a
// condition count.
func readMakefile(text string) *makefile {
	m := &makefile{vars: map[string]string{}}
	var rule *makeRule
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		for strings.HasSuffix(l, "\\") && i+1 < len(lines) {
			i++
			l += "\n" + lines[i]
		}
		if strings.HasPrefix(l, "\t") && rule != nil {
			rule.text += "\n" + l
			rule.recipe = append(rule.recipe, strings.TrimSpace(l))
			continue
		}
		plain := strings.TrimSpace(l)
		if plain == "" || strings.HasPrefix(plain, "#") {
			continue
		}
		if d := makeDefines.FindStringSubmatch(l); d != nil {
			for i+1 < len(lines) && !strings.HasPrefix(strings.TrimSpace(l[strings.LastIndex(l, "\n")+1:]), "endef") {
				i++
				l += "\n" + lines[i]
			}
			m.vars[d[1]] += l + "\n"
			continue
		}
		if a := makeAssigns.FindStringSubmatch(l); a != nil {
			m.vars[a[1]] += l + "\n"
			m.partial = m.partial || a[1] == ".RECIPEPREFIX"
			if strings.Contains(l, "$(shell") || strings.Contains(l, "${shell") || strings.HasPrefix(strings.TrimLeft(l[strings.Index(l, a[1])+len(a[1]):], " "), "!=") {
				m.always = append(m.always, l)
			}
			continue
		}
		if makeIncludes.MatchString(l) {
			m.partial = true
			continue
		}
		if makeIfs.MatchString(l) {
			continue
		}
		if strings.HasPrefix(plain, "$(") || strings.HasPrefix(plain, "${") {
			if !strings.Contains(m.expand(l, 0), ":") || strings.HasPrefix(plain, "$(eval") || strings.HasPrefix(plain, "$(shell") || strings.HasPrefix(plain, "$(foreach") {
				m.always = append(m.always, l)
				continue
			}
		}
		head, inline, _ := strings.Cut(l, ";")
		head, _, _ = strings.Cut(head, " #")
		targets, needs, ok := strings.Cut(strings.ReplaceAll(head, "\\\n", " "), ":")
		if t := m.expand(head, 0); ok && strings.Contains(targets, "$") {
			targets, needs, _ = strings.Cut(strings.ReplaceAll(t, "\\\n", " "), ":")
		}
		if !ok {
			continue // export, vpath and the like
		}
		rule = &makeRule{targets: strings.Fields(targets), needs: strings.Fields(strings.TrimLeft(strings.ReplaceAll(needs, "|", " "), ":")), text: head}
		if inline != "" {
			rule.text, rule.recipe = l, []string{strings.TrimSpace(inline)}
		}
		m.rules = append(m.rules, rule)
		if m.first == "" && len(rule.targets) > 0 && !strings.HasPrefix(rule.targets[0], ".") && !strings.Contains(rule.targets[0], "%") {
			m.first = rule.targets[0]
		}
	}
	if goal := m.vars[".DEFAULT_GOAL"]; goal != "" {
		_, v, _ := strings.Cut(goal, "=")
		m.first = strings.TrimSpace(m.expand(v, 0))
	}
	return m
}

// expand puts the values of variables in their place.
func (m *makefile) expand(s string, depth int) string {
	if depth > 5 || len(s) > scriptBytes || !strings.Contains(s, "$") {
		return s
	}
	for name, set := range m.vars {
		if strings.Contains(s, "("+name+")") || strings.Contains(s, "{"+name+"}") {
			_, v, _ := strings.Cut(set, "=")
			v = truncateBytes(m.expand(strings.TrimSpace(v), depth+1), scriptBytes)
			s = strings.NewReplacer("$("+name+")", v, "${"+name+"}", v).Replace(s)
		}
	}
	return s
}

// behind are the rules that a target runs, those it needs first.
func (m *makefile) behind(target string, seen map[*makeRule]bool, asked map[string]bool) (out []*makeRule, found bool) {
	if asked[target] {
		return nil, true
	}
	asked[target] = true
	matches := func(r *makeRule, pattern bool) bool {
		return slices.ContainsFunc(r.targets, func(t string) bool {
			before, after, wild := strings.Cut(t, "%")
			if wild && pattern {
				return len(target) > len(before)+len(after) && strings.HasPrefix(target, before) && strings.HasSuffix(target, after)
			}
			return t == target
		})
	}
	for _, pattern := range []bool{false, true} {
		if pattern && hasRecipe(out) {
			break
		}
		for _, r := range m.rules {
			if !matches(r, pattern) {
				continue
			}
			found = true
			if seen[r] {
				continue
			}
			seen[r] = true
			for _, n := range r.needs {
				before, _ := m.behind(m.expand(n, 0), seen, asked)
				out = append(out, before...)
			}
			out = append(out, r)
		}
	}
	return out, found
}

func hasRecipe(rules []*makeRule) bool {
	return slices.ContainsFunc(rules, func(r *makeRule) bool { return len(r.recipe) > 0 })
}

// uses are the lines that set the variables of a text, and those of their
// values.
func (m *makefile) uses(text string, seen map[string]bool) (out []string) {
	for _, u := range makeUses.FindAllStringSubmatch(text, -1) {
		name := u[1] + u[2]
		if set := m.vars[name]; set != "" && !seen[name] {
			seen[name] = true
			out = append(append(out, m.uses(set, seen)...), strings.TrimRight(set, "\n"))
		}
	}
	return out
}

func (r *scriptReader) make(call string, args []shellWord, dir string, depth int) {
	var targets []string
	file := ""
	for i := 0; i < len(args); i++ {
		w := args[i].text
		next := func() string {
			if i++; i < len(args) && !args[i].open {
				return args[i].text
			}
			return ""
		}
		switch {
		case args[i].open:
			r.missing(call)
			return
		case w == "-C" || w == "--directory":
			dir = fromFolder(dir, next())
		case strings.HasPrefix(w, "--directory="):
			dir = fromFolder(dir, w[len("--directory="):])
		case strings.HasPrefix(w, "-C"):
			dir = fromFolder(dir, w[2:])
		case w == "-f" || w == "--file" || w == "--makefile":
			file = next()
		case strings.HasPrefix(w, "-f"):
			file = w[2:]
		case w == "-I" || w == "-o" || w == "-W":
			i++
		case w == "-j" || w == "-l":
			if i+1 < len(args) && strings.Trim(args[i+1].text, "0123456789.") == "" {
				i++
			}
		case strings.HasPrefix(w, "-") || strings.Contains(w, "="):
		default:
			targets = append(targets, w)
		}
	}
	names := []string{"GNUmakefile", "makefile", "Makefile"}
	if file != "" {
		names = []string{file}
	}
	path := ""
	if entries, err := os.ReadDir(dir); file == "" && err == nil {
		// By the name as it is written, where the system does not mind.
		names = slices.DeleteFunc(names, func(n string) bool {
			return !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == n })
		})
	}
	for _, n := range names {
		if p := fromFolder(dir, n); p != "" {
			if _, err := os.Lstat(p); err == nil {
				path = p
				break
			}
		}
	}
	text, ok := "", false
	if path != "" {
		text, ok = r.read(path)
	}
	if !ok {
		r.missing(call)
		return
	}
	m := readMakefile(text)
	if len(targets) == 0 {
		targets = []string{m.first}
	}
	var rules []*makeRule
	seen, asked := map[*makeRule]bool{}, map[string]bool{}
	for _, t := range targets {
		more, found := m.behind(t, seen, asked)
		if rules = append(rules, more...); !found || !hasRecipe(more) && len(targets) == 1 {
			r.missing("make " + t)
		}
	}
	if m.partial {
		r.missing(call + " (" + filepath.Base(path) + " includes other files)")
	}
	if len(rules) == 0 {
		return
	}
	var parts, recipe []string
	for _, rule := range rules {
		parts = append(parts, rule.text)
		recipe = append(recipe, rule.recipe...)
	}
	parts = append(m.always, parts...)
	body := strings.Join(parts, "\n")
	set := m.uses(body, map[string]bool{})
	set = slices.DeleteFunc(set, func(s string) bool { return slices.Contains(m.always, s) })
	if body = strings.Join(append(set, body), "\n"); strings.TrimSpace(body) == "" || !r.show(call, path, body) {
		return
	}
	for _, l := range recipe {
		l = strings.ReplaceAll(m.expand(makeSelf.ReplaceAllString(strings.TrimLeft(l, "@-+ "), "make"), 0), "$$", "$")
		r.line(l, dir, depth+1)
	}
}
