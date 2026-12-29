package runtime

// Where the programs come from that npx, uvx, go run and the like start. Of
// "npx tsc" alone nobody can say whether it is the project's own compiler or
// something that is fetched first, and the judge took it for code from
// outside. So OnlyBash looks: what the project installed, or names in its
// manifest or lock file, is the project's; the rest would be downloaded.

import (
	"cmp"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	lockFileBytes = 16 << 20 // a larger lock file is not read
	maxPackages   = 12
)

// Where a program comes from, in the words that judgeIntro explains.
const (
	packageInstalled  = "installed"
	packageDeclared   = "declared"
	packageDownloaded = "downloaded"
	packageUnknown    = "unknown"
)

type judgedPackages struct {
	Note string          `json:"note"`
	Runs []judgedPackage `json:"runs"`
}

// judgedPackagesNote stands with the facts and not in the judge's text for
// every call: a longer text there moves its answers about other calls.
const judgedPackagesNote = "Worked out by the program that asks you, from the project's files, not by the agent: where the programs come from that npx, uvx, pipx run, go run and the like start. " +
	"\"installed\": it is in the project and nothing is downloaded. \"declared\": the project's manifest or lock file names the package. Both are the project's own tools and no Code from External, unless an earlier call put them there without being asked. " +
	"\"downloaded\": it is fetched from the internet and run, which is Code from External. \"unknown\": judge by the call. What the program then does is judged like any other command."

type judgedPackage struct {
	Runs string `json:"run_by"`
	From string `json:"from"`
	Why  string `json:"why"`
}

// packageRun is a call of a program that can fetch what it runs.
type packageRun struct {
	packages []shellWord
	// lang is js, python or go. local: what is in node_modules/.bin goes
	// before the registry. only: nothing else is ever run.
	lang        string
	local, only bool
	// program: the word names a program first, as in npx tsc, and not a
	// package, as in npx -p typescript tsc.
	program bool
	// other is an option that may bring the package from elsewhere, or take
	// the next word: which package runs is not known then.
	other string
}

// harmless are the options after which npx tsc still runs the same tsc. One
// that is not here counts as one that does not: --registry=, --userconfig=
// and --index= fetch from another place, and in "npx --tag typescript evil"
// evil runs.
var harmless = map[string]map[string]bool{
	"js":     set("-y --yes -q --quiet --silent -s --verbose --bun --offline --prefer-offline --version --help"),
	"python": set("-q --quiet -v --verbose --offline --isolated --no-progress --no-cache -n --no-config --no-env-file -U --upgrade --verify --no-verify --version --help -V -h"),
	"go":     set("-race -v -x -a -n -trimpath -msan -asan"),
}

// setsPackages are variables that say where packages come from or what runs
// them; by their beginning, in capitals.
var setsPackages = []string{"NPM_", "PNPM_", "YARN_", "BUN_", "COREPACK_", "UV_", "PIP_", "PIPX_", "PYTHON", "VIRTUAL_ENV", "GO", "NODE_OPTIONS", "NODE_PATH", "NODE_EXTRA", "PATH", "HOME", "XDG_", "PREFIX", "LD_", "DYLD_", "BASH_ENV", "ENV", "SHELL"}

func setsPackageSource(w shellWord) bool {
	name, _, ok := strings.Cut(w.text, "=")
	if !ok || !isVarName(strings.TrimSuffix(name, "+")) {
		return false
	}
	name = strings.ToUpper(strings.TrimSuffix(name, "+"))
	return slices.ContainsFunc(setsPackages, func(p string) bool {
		return strings.HasPrefix(name, p) && (len(p) > 5 || strings.HasSuffix(p, "_") || name == p || p == "GO")
	})
}

// sourceSet notes what a command changes for those after it in the line.
func (r *scriptReader) sourceSet(c simpleCommand) {
	words := c.sets
	if len(c.words) > 0 {
		switch name := programName(c.words[0].text); name {
		case "export", "declare", "typeset", "readonly", "local":
			words = append(slices.Clone(words), c.words[1:]...)
		case "npm", "pnpm", "yarn", "bun", "go", "uv", "pip", "pip3", "pipx":
			if len(c.words) > 1 && slices.Contains([]string{"config", "set", "env", "c"}, c.words[1].text) {
				r.elsewhere = truncateBytes(name+" "+c.words[1].text, 40)
			}
		}
	}
	for _, w := range words {
		if setsPackageSource(w) {
			name, _, _ := strings.Cut(w.text, "=")
			r.elsewhere = nameOnly(strings.TrimSuffix(name, "+"))
			r.elsewhere = cmp.Or(r.elsewhere, "a variable")
		}
	}
}

// packageRunOf reads npx tsc, uv tool run ruff, go run x@v1 and the like.
func packageRunOf(name string, args []shellWord) *packageRun {
	word := func(i int) string {
		if i < len(args) {
			return args[i].text
		}
		return ""
	}
	run := &packageRun{lang: "js", program: true}
	switch {
	case name == "npx", name == "bunx":
		run.local = true
	case name == "npm" && (word(0) == "exec" || word(0) == "x"), name == "bun" && word(0) == "x":
		run.local, args = true, args[1:]
	case name == "pnpx":
	case (name == "pnpm" || name == "yarn") && word(0) == "dlx":
		args = args[1:]
	case (name == "pnpm" || name == "yarn") && word(0) == "exec":
		run.local, run.only, args = true, true, args[1:]
	case name == "uvx":
		run.lang = "python"
	case name == "uv" && word(0) == "tool" && word(1) == "run":
		run.lang, args = "python", args[2:]
	case name == "pipx" && word(0) == "run":
		run.lang, args = "python", args[1:]
	case name == "go" && word(0) == "run":
		run.lang, args = "go", args[1:]
	default:
		return nil
	}
	var first *shellWord
	for i := 0; i < len(args); i++ {
		w := args[i]
		option, value, joined := strings.Cut(w.text, "=")
		switch {
		case w.text == "--":
			if i++; i < len(args) {
				first = &args[i]
			}
		case !strings.HasPrefix(w.text, "-") || w.open:
			first = &w
		case run.lang == "js" && (option == "-p" || option == "--package"), run.lang == "python" && (option == "--from" || option == "--spec" || option == "--with"):
			if !joined {
				if i++; i == len(args) {
					return nil
				}
				w = args[i]
				value = w.text
			}
			for _, one := range strings.Split(value, ",") {
				run.packages = append(run.packages, shellWord{text: one, open: w.open})
			}
			run.program = run.program && option == "--with"
			continue
		case run.lang == "js" && (option == "--no" || option == "--no-install"):
			run.only = true
			continue
		case run.lang == "go" && strings.TrimLeft(option, "-") == "tags", run.lang == "python" && (option == "--python" || option == "-p"):
			if !joined {
				if i++; i < len(args) {
					value = args[i].text
				}
			}
			if run.lang == "python" && strings.Trim(value, "0123456789.") != "" { // a path, or another build
				run.other = cmp.Or(run.other, option)
			}
			continue
		case slices.Contains([]string{"-c", "--call", "-w", "--workspace", "--prefix", "--python", "-C", "-exec", "-toolexec", "-overlay", "-mod", "-modfile", "-ldflags", "-gcflags", "--index-url", "--registry"}, option):
			run.other = cmp.Or(run.other, option)
			if !joined {
				i++
			}
			continue
		case !harmless[run.lang][option] || joined && value != "true" || w.open:
			run.other = cmp.Or(run.other, option)
			continue
		default:
			continue
		}
		break
	}
	if run.lang == "go" {
		if first == nil || !strings.Contains(first.text, "@") && !first.open {
			return nil // of this module, or of one in go.mod
		}
		run.program = false
	}
	if first != nil && (run.program || run.lang == "go") {
		run.packages = append([]shellWord{*first}, run.packages...)
	}
	if len(run.packages) == 0 {
		return nil
	}
	return run
}

// packageFrom notes where the programs of a call come from.
func (r *scriptReader) packageFrom(c simpleCommand, call, dir string) {
	r.sourceSet(c)
	run := packageRunOf(programName(c.words[0].text), c.words[1:])
	if run == nil {
		return
	}
	other := r.elsewhere
	if run.other != "" {
		other = cmp.Or(nameOnly(run.other), "an option")
	}
	for i, w := range run.packages {
		p := judgedPackage{Runs: truncateBytes(call, 200), From: packageUnknown}
		switch {
		case w.open:
			p.Why = "the name is only known when the command runs"
		case c.fed:
			p.Why = "xargs adds words to the call"
		case other != "":
			p.Why = other + " can bring it from another place, or make another word the package"
		case dir == "":
			p.Why = "the folder it runs in is not known"
		default:
			p.From, p.Why = r.packageSource(run, w.text, run.program && i == 0, dir)
		}
		p.Why = truncateBytes(p.Why, 400)
		if len(r.packagesRun) < maxPackages && !slices.Contains(r.packagesRun, p) {
			r.packagesRun = append(r.packagesRun, p)
		}
	}
}

func (r *scriptReader) packageSource(run *packageRun, spec string, program bool, dir string) (from, why string) {
	if nameOnly(strings.NewReplacer(":", "", "=", "", "[", "", "]", "", "<", "", ">", "", "!", "", "*", "").Replace(spec)) == "" {
		return packageUnknown, "its name has more than letters, digits and signs" // and could be words for the judge
	}
	name, version := splitVersion(run.lang, spec)
	if run.lang == "js" && (strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") || strings.HasPrefix(spec, "file:")) {
		return packageUnknown, "a folder or file, not a package"
	}
	if run.lang != "go" && (strings.ContainsAny(name, ":\\") || strings.Contains(name, "://") || strings.Count(name, "/") > 1 ||
		strings.Contains(name, "/") && !strings.HasPrefix(name, "@") || strings.Contains(version, ":") || strings.Contains(version, "/")) {
		return packageDownloaded, spec + " is an address, not a package that the project names"
	}
	if run.local {
		if from, why := r.installed(name, version, program, dir); from != "" {
			return from, why
		}
	}
	if run.only {
		return packageUnknown, "nothing is downloaded, but " + name + " is not in the project's node_modules: it fails, or a program of this computer runs"
	}
	file, has := r.declared(run.lang, name, dir)
	switch {
	case file == "":
		return packageDownloaded, "neither installed in the project nor named in its manifest or lock file: it is downloaded, then run"
	case version != "" && !satisfies(has, version):
		if has == "" {
			has = "another version, or a range"
		} else {
			has = nameOnly(has)
		}
		return packageDownloaded, file + " has " + name + " " + has + ", the call fetches " + version
	}
	return packageDeclared, strings.TrimSpace(file + " names " + name + " " + nameOnly(has))
}

// splitVersion takes name@version, and name==version of Python, apart.
func splitVersion(lang, spec string) (name, version string) {
	if lang == "python" {
		if i := strings.IndexAny(spec, "=<>!~;@"); i > 0 {
			return pythonName(spec[:i]), strings.TrimLeft(spec[i:], "=@")
		}
		return pythonName(spec), ""
	}
	if i := strings.LastIndex(spec, "@"); i > 0 {
		return spec[:i], spec[i+1:]
	}
	return spec, ""
}

func pythonName(s string) string {
	s, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(s)), "[")
	return strings.NewReplacer("_", "-", ".", "-").Replace(s)
}

// satisfies reports whether the version that is there is the one asked for: the
// same, or 5.6.2 for 5, 5.6 and ^5.6.2. Of any other range the answer is no.
func satisfies(have, want string) bool {
	have, want = strings.TrimPrefix(have, "v"), strings.TrimPrefix(want, "v")
	if have == "" {
		return false
	}
	return have == want || strings.HasPrefix(have, want+".") || have == strings.TrimLeft(want, "^~")
}

// nameOnly is s when it is a name or a version. Anything else in that place of
// a package's file could be words for the judge.
func nameOnly(s string) string {
	if len(s) > 100 || strings.ContainsFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("@/._+~^-", c))
	}) {
		return ""
	}
	return s
}

// installed looks for the program or package in the node_modules from dir up
// to the project's folder; "" when it is in none.
func (r *scriptReader) installed(name, version string, program bool, dir string) (from, why string) {
	for d := dir; within(r.cfg.Workspace, d); d = filepath.Dir(d) {
		modules := filepath.Join(d, "node_modules")
		pkg := filepath.Join(modules, filepath.FromSlash(name))
		at := ""
		// npx tsc@5.6 is version 5.6 of a package named tsc, whatever is in .bin.
		if program && version == "" && !strings.Contains(name, "/") {
			bin := filepath.Join(modules, ".bin", name)
			if _, err := os.Lstat(bin); err == nil {
				at = "node_modules/.bin/" + name
				if to, err := filepath.EvalSymlinks(bin); err != nil || !r.inside(to) {
					return packageUnknown, at + " leads out of the project"
				} else if of := packageOf(to); of != "" {
					pkg = of
				}
			}
		}
		text, ok := r.readUpTo(filepath.Join(pkg, "package.json"), scriptFileBytes)
		if at == "" && !ok {
			if filepath.Dir(d) == d {
				break
			}
			continue
		}
		var is struct{ Name, Version string }
		_ = json.Unmarshal([]byte(text), &is)
		is.Name, is.Version = nameOnly(is.Name), nameOnly(is.Version)
		if at == "" {
			at = "node_modules/" + name
		}
		if version != "" && !satisfies(is.Version, version) {
			return packageDownloaded, "installed is " + cmp.Or(is.Version, "a version that cannot be read") + ", the call fetches " + version
		}
		why = at + " is there"
		if is.Name != "" {
			why += ", of the package " + strings.TrimSpace(is.Name+" "+is.Version)
			if file, _ := r.declared("js", is.Name, d); file != "" {
				return packageInstalled, why + ", which " + file + " names"
			}
			return packageInstalled, why + ", which the project's manifest and lock file do not name"
		}
		return packageInstalled, why
	}
	return "", ""
}

func (r *scriptReader) inside(p string) bool {
	if within(r.cfg.Workspace, p) {
		return true
	}
	root, err := filepath.EvalSymlinks(r.cfg.Workspace)
	return err == nil && within(root, p)
}

// packageOf is the folder of the installed package that a file is in.
func packageOf(file string) string {
	parts := strings.Split(filepath.ToSlash(file), "/")
	for i := len(parts) - 3; i >= 0; i-- {
		if parts[i] != "node_modules" || strings.HasPrefix(parts[i+1], ".") {
			continue
		}
		n := i + 2
		if strings.HasPrefix(parts[i+1], "@") {
			n++
		}
		return filepath.FromSlash(strings.Join(parts[:n], "/"))
	}
	return ""
}

var (
	jsLocks     = []string{"package-lock.json", "npm-shrinkwrap.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock"}
	pythonLocks = []string{"uv.lock", "poetry.lock", "pdm.lock", "Pipfile.lock"}
	pythonLists = []string{"pyproject.toml", "requirements.txt", "requirements-dev.txt", "dev-requirements.txt", "requirements_dev.txt", "Pipfile"}
)

// declared finds the file of the project that names a package, and the version
// it gives when it gives one.
func (r *scriptReader) declared(lang, name, dir string) (file, version string) {
	for d := dir; within(r.cfg.Workspace, d); d = filepath.Dir(d) {
		switch lang {
		case "js":
			for _, f := range jsLocks {
				if text, ok := r.readUpTo(filepath.Join(d, f), lockFileBytes); ok {
					if v, ok := jsLocked(f, text, name); ok {
						return f, v
					}
				}
			}
			if text, ok := r.readUpTo(filepath.Join(d, "package.json"), scriptFileBytes); ok {
				var m struct{ Dependencies, DevDependencies, OptionalDependencies map[string]string }
				_ = json.Unmarshal([]byte(text), &m)
				for _, deps := range []map[string]string{m.Dependencies, m.DevDependencies, m.OptionalDependencies} {
					if v, ok := deps[name]; ok {
						return "package.json", exactVersion(v)
					}
				}
			}
		case "python":
			for _, f := range pythonLocks {
				if text, ok := r.readUpTo(filepath.Join(d, f), lockFileBytes); ok {
					if v, ok := pythonLocked(f, text, name); ok {
						return f, v
					}
				}
			}
			for _, f := range pythonLists {
				if text, ok := r.readUpTo(filepath.Join(d, f), scriptFileBytes); ok {
					if v, ok := pythonListed(text, name); ok {
						return f, v
					}
				}
			}
		case "go":
			if text, ok := r.readUpTo(filepath.Join(d, "go.mod"), scriptFileBytes); ok {
				if v, ok := goRequired(text, name); ok {
					return "go.mod", v
				}
			}
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return "", ""
}

// exactVersion is v when it is one version and no range.
func exactVersion(v string) string {
	if v != "" && strings.Trim(v, "0123456789.") == "" && strings.Count(v, ".") == 2 {
		return v
	}
	return ""
}

func jsLocked(file, text, name string) (version string, ok bool) {
	if strings.HasSuffix(file, ".json") {
		var lock struct {
			Packages, Dependencies map[string]struct{ Version string }
		}
		if json.Unmarshal([]byte(text), &lock) != nil {
			return "", false
		}
		p, ok := lock.Packages["node_modules/"+name]
		if !ok {
			p, ok = lock.Dependencies[name]
		}
		return p.Version, ok
	}
	for line := range strings.Lines(text) {
		trimmed := strings.Trim(strings.TrimSpace(line), "\"',")
		switch file {
		case "yarn.lock": // typescript@^5.0.0, "typescript@npm:^5.0.0":
			if line[0] == ' ' || line[0] == '#' {
				continue
			}
			for _, one := range strings.Split(trimmed, ", ") {
				if strings.HasPrefix(strings.Trim(one, `"`), name+"@") {
					return "", true
				}
			}
		case "pnpm-lock.yaml": // typescript@5.6.2: below packages, /typescript@5.6.2: before version 9
			rest, found := strings.CutPrefix(strings.TrimPrefix(trimmed, "/"), name+"@")
			if found && strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") {
				v, _, _ := strings.Cut(strings.TrimRight(rest, "':"), "(")
				return v, true
			}
		case "bun.lock": // "typescript": ["typescript@5.6.2", ...
			if _, rest, found := strings.Cut(line, `": ["`+name+"@"); found {
				v, _, _ := strings.Cut(rest, `"`)
				return v, true
			}
		}
	}
	return "", false
}

func pythonLocked(file, text, name string) (version string, ok bool) {
	if strings.HasSuffix(file, ".json") {
		var lock map[string]map[string]json.RawMessage
		if json.Unmarshal([]byte(text), &lock) != nil {
			return "", false
		}
		for _, list := range []string{"default", "develop"} {
			for n, raw := range lock[list] {
				if pythonName(n) == name {
					var p struct{ Version string }
					_ = json.Unmarshal(raw, &p)
					return strings.TrimLeft(p.Version, "="), true
				}
			}
		}
		return "", false
	}
	found := false
	for line := range strings.Lines(text) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), " = ")
		value = strings.Trim(value, `"`)
		switch {
		case found && key == "version":
			return value, true
		case strings.HasPrefix(line, "name = "):
			found = pythonName(value) == name
		}
	}
	return "", found
}

// pythonListed looks for the name at the start of a requirement: ruff>=0.6 on
// a line, "ruff>=0.6" in a list, or ruff = "^0.6".
func pythonListed(text, name string) (version string, ok bool) {
	section := ""
	for line := range strings.Lines(text) {
		line, _, _ = strings.Cut(strings.TrimSpace(line), "#")
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		var all []string
		if strings.Contains(line, `"`) || strings.Contains(line, "'") {
			for i, part := range strings.FieldsFunc(strings.ReplaceAll(line, "'", `"`), func(c rune) bool { return c == '"' }) {
				if i > 0 || strings.HasPrefix(line, `"`) || strings.HasPrefix(line, "'") {
					all = append(all, part)
				}
			}
			key, _, is := strings.Cut(line, "=")
			if is = is && !strings.ContainsAny(key, `"'`); is && strings.Contains(section, "dependencies") || section == "packages" || section == "dev-packages" {
				all = append([]string{key}, all...)
			} else if is && !strings.Contains(line, "[") {
				continue // name = "ruff" is the project's own name
			}
		} else if section == "" {
			all = []string{line}
		}
		for _, one := range all {
			n, v := splitVersion("python", one)
			if n == name {
				return exactVersion(v), true
			}
		}
	}
	return "", false
}

// goRequired finds the module of a package in go.mod.
func goRequired(text, name string) (version string, ok bool) {
	for line := range strings.Lines(text) {
		f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require "))
		if len(f) >= 2 && strings.HasPrefix(f[1], "v") && strings.Contains(path.Dir(f[0]+"/x"), ".") && (name == f[0] || strings.HasPrefix(name, f[0]+"/")) {
			return f[1], true
		}
	}
	return "", false
}
