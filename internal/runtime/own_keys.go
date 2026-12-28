package runtime

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// OnlyBash's own keys (auth.json and the like) are read in no mode without a
// yes of the person, also by commands that otherwise run because they only
// read. This sees the files that a line names, with links, wildcards and cd,
// and the programs that go through a folder with a key in it. A program that
// puts the name together itself is out of its sight: the sandbox hides the
// files from that one.

// ownKeys are the files with keys that exist.
type ownKeys struct {
	home  string // with links followed
	files []string
	infos []os.FileInfo
}

func findOwnKeys() ownKeys {
	home := config.Home()
	k := ownKeys{home: followLinks(home, 0)}
	for _, f := range config.KeyFiles(home) {
		if info, err := os.Stat(f); err == nil {
			k.files, k.infos = append(k.files, followLinks(f, 0)), append(k.infos, info)
		}
	}
	return k
}

// is reports whether p is one of the files, under any name.
func (k *ownKeys) is(p string) bool {
	info, err := os.Stat(p)
	return err == nil && slices.ContainsFunc(k.infos, func(i os.FileInfo) bool { return os.SameFile(i, info) })
}

// under reports whether one of the files is somewhere in the folder p.
func (k *ownKeys) under(p string) bool {
	return slices.ContainsFunc(k.files, func(f string) bool { return f != p && within(p, f) })
}

// said reports whether text has the name of the folder and that of a file.
func (k *ownKeys) said(text string) bool {
	return k.folderSaid(text) && slices.ContainsFunc(k.files, func(f string) bool { return strings.Contains(text, filepath.Base(f)) })
}

func (k *ownKeys) folderSaid(text string) bool {
	return strings.Contains(text, filepath.Base(k.home)) || strings.Contains(text, filepath.Base(config.Home())) ||
		strings.Contains(text, "ONLYBASH_HOME") || strings.Contains(text, "ONLYBASH_CONFIG_DIR")
}

// noContents are the programs that show at most names and sizes of files.
var noContents = set(`ls tree stat test [ du df basename dirname realpath readlink echo printf which type pwd mkdir rmdir rm chmod chown touch true false`)

// takesAll are the programs that read or move every file of a folder.
var takesAll = set(`mv tar bsdtar zip 7z 7za rsync cpio ditto`)

const keysWhy = "It can read OnlyBash's own stored keys"

// keysInCommand says why a command may read one of the files, or "".
func keysInCommand(line, root string) string {
	if k := findOwnKeys(); len(k.files) > 0 && k.readBy(line, root, 0) {
		return keysWhy
	}
	return ""
}

func (k *ownKeys) readBy(line, root string, depth int) bool {
	plain := strings.NewReplacer(`\`, "", `'`, "", `"`, "").Replace(line)
	cmds := readCommands(line)
	// Files found by one program are read by another.
	names := strings.Contains(plain, "xargs") || strings.Contains(plain, "parallel") ||
		slices.ContainsFunc(cmds, func(c simpleCommand) bool { return len(c.words) > 0 && c.words[0].text == "read" })
	if names && k.folderSaid(plain) {
		return true
	}
	handsOn := names || slices.ContainsFunc(cmds, func(c simpleCommand) bool { return c.nested })
	dirs := []string{root}
	for _, c := range cmds {
		for _, r := range c.redirs {
			if r.read && k.named(k.expand([]shellWord{r.target}, dirs, plain), dirs, plain, true) {
				return true
			}
		}
		if len(c.words) == 0 {
			continue
		}
		name := filepath.Base(c.words[0].text)
		if name == "cd" || name == "pushd" {
			for _, w := range k.expand(c.words[1:], dirs, plain) {
				for _, p := range k.places(w, dirs) {
					if info, err := os.Stat(p); err == nil && info.IsDir() && len(dirs) < maxDirs {
						dirs = append(dirs, followLinks(p, 0))
					}
				}
			}
			continue
		}
		if noContents[name] {
			continue
		}
		words := k.expand(c.words[1:], dirs, plain)
		if depth < 3 && (runsOthers[name] || name == "eval") {
			for _, w := range words {
				for _, d := range dirs {
					if strings.ContainsAny(w.text, " \t\n;<") && k.readBy(w.text, d, depth+1) {
						return true
					}
				}
			}
			if k.said(plain) { // also in a here-document
				return true
			}
		}
		searches := name == "rg" || strings.HasSuffix(name, "grep")
		if k.named(words, dirs, plain, !searches && name != "git" && name != "gh") || k.walked(name, words, dirs, handsOn) {
			return true
		}
	}
	return false
}

// expand is expandGlobs without the hidden files that * leaves out.
func (k *ownKeys) expand(words []shellWord, dirs []string, plain string) (out []shellWord) {
	for _, w := range words {
		for _, x := range expandGlobs([]shellWord{w}, dirs) {
			if !x.open && w.open && !strings.Contains(plain, "dotglob") && hiddenByGlob(w.text, x.text) {
				continue
			}
			out = append(out, x)
		}
	}
	return out
}

// hiddenByGlob reports whether path has a hidden name where the pattern, from
// its end, has a wildcard at the start.
func hiddenByGlob(pattern, path string) bool {
	p, f := strings.Split(pattern, "/"), strings.Split(path, "/")
	for i := 1; i <= min(len(p), len(f)); i++ {
		if a, b := p[len(p)-i], f[len(f)-i]; strings.HasPrefix(b, ".") && (strings.HasPrefix(a, "*") || strings.HasPrefix(a, "?")) {
			return true
		}
	}
	return false
}

// places are the paths a word may mean, also as the value of an option
// (--file=x, @x, -fx).
func (k *ownKeys) places(w shellWord, dirs []string) (out []string) {
	texts := []string{w.text}
	for _, sep := range []string{"=", "@"} {
		if _, v, ok := strings.Cut(w.text, sep); ok && v != "" {
			texts = append(texts, v, strings.TrimPrefix(v, "@"))
		}
	}
	if i := strings.IndexAny(w.text, "/~."); i > 1 && w.text[0] == '-' {
		texts = append(texts, w.text[i:])
	}
	for _, p := range texts {
		if !w.quoted || p != w.text {
			p = expandHome(p)
		}
		p, abs, ok := nativePath(p)
		if !ok || p == "" {
			continue
		}
		if abs {
			out = append(out, p)
			continue
		}
		for _, d := range dirs {
			out = append(out, d+string(filepath.Separator)+p)
		}
	}
	return out
}

// named reports whether one of the words is one of the files, or may be.
func (k *ownKeys) named(words []shellWord, dirs []string, plain string, anywhere bool) bool {
	for _, w := range words {
		if anywhere && k.said(w.text) {
			return true
		}
		if w.open {
			if k.folderSaid(plain) && (w.subst || strings.Contains(w.text, "$")) || k.mayBe(w, dirs) {
				return true
			}
			continue
		}
		if slices.ContainsFunc(k.places(w, dirs), k.is) {
			return true
		}
	}
	return false
}

// mayBe reports whether a word with something open in it fits one of the
// files. Of one with a variable, the rest has to have a file's whole name.
func (k *ownKeys) mayBe(w shellWord, dirs []string) bool {
	if i := strings.LastIndexByte(w.text, '/'); strings.Contains(w.text, "$") {
		return i >= 0 && slices.ContainsFunc(k.files, func(f string) bool { return filepath.Base(f) == w.text[i+1:] })
	}
	first := strings.IndexAny(w.text, "*?[{")
	if first < 0 || w.subst {
		return false
	}
	cut := strings.LastIndexByte(w.text[:first], '/') + 1
	before, rest := w.text[:cut], w.text[cut:]
	in := dirs
	if before != "" {
		in = k.places(shellWord{text: before, quoted: w.quoted && !strings.HasPrefix(before, "~")}, dirs)
	}
	// What is in brackets counts as anything.
	var parts []string
	for rest != "" {
		i := strings.IndexAny(rest, "*?[{")
		if i < 0 {
			break
		}
		parts = append(parts, rest[:i])
		if end := strings.IndexAny(rest[i:], "]}"); (rest[i] == '[' || rest[i] == '{') && end > 0 {
			i += end
		}
		rest = rest[i+1:]
	}
	parts = append(parts, rest)
	for _, d := range in {
		d = followLinks(d, 0)
		for _, f := range k.files {
			rel, err := filepath.Rel(d, f)
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
			rel = filepath.ToSlash(rel)
			if fits(rel, parts) && (parts[0] != "" || rel[0] != '.') {
				return true
			}
		}
	}
	return false
}

// fits reports whether s has the parts in their order, the first at its start
// and the last at its end.
func fits(s string, parts []string) bool {
	s, ok := strings.CutPrefix(s, parts[0])
	if !ok {
		return false
	}
	last := parts[len(parts)-1]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(s, p)
		if i < 0 {
			return false
		}
		s = s[i+len(p):]
	}
	return strings.HasSuffix(s, last)
}

// walked reports whether a program goes through a folder with one of the
// files in it and reads what it finds.
func (k *ownKeys) walked(name string, words []shellWord, dirs []string, handsOn bool) bool {
	has := func(short string, long ...string) bool {
		return slices.ContainsFunc(words, func(w shellWord) bool {
			if strings.HasPrefix(w.text, "--") || !strings.HasPrefix(w.text, "-") {
				return slices.Contains(long, w.text)
			}
			return strings.ContainsAny(w.text[1:], short) || slices.Contains(long, w.text)
		})
	}
	all, here := false, false // reads all of it; the working folder when none is named
	switch name {
	case "grep", "egrep", "fgrep", "zgrep":
		all = has("rR", "--recursive", "--dereference-recursive", "--directories=recurse", "recurse")
		here = all
		if slices.ContainsFunc(words, func(w shellWord) bool {
			v, ok := strings.CutPrefix(w.text, "--exclude-dir=")
			return ok && v == filepath.Base(k.home)
		}) {
			return false
		}
	case "rg", "ag":
		all = has(".", "--hidden", "--unrestricted") || strings.Count(joinedShort(words), "u") > 1 || name == "ag" && has("u")
		here = all
	case "find", "fd", "fdfind":
		runs := has("", "-exec", "-execdir", "-ok", "-okdir", "-x", "-X", "--exec", "--exec-batch")
		all = (runs || handsOn) && (name != "find" || k.sought(words)) && (name == "find" || has("Hu", "--hidden", "--unrestricted"))
		here = all
	case "cp", "scp":
		all = has("rRa", "--recursive", "--archive")
	case "diff":
		all = has("r", "--recursive")
	case "git":
		all = has("", "--no-index")
	default:
		all = takesAll[name]
	}
	folder := false
	for _, w := range words {
		if w.open {
			continue
		}
		for _, p := range k.places(w, dirs) {
			if info, err := os.Stat(p); err != nil || !info.IsDir() {
				continue
			}
			folder = true
			real := followLinks(p, 0)
			// Of the folder itself every other program counts, too.
			if k.under(real) && (all || within(k.home, real) && filePrograms[name] == 0 && name != "git" && name != "find" && name != "fd" && name != "fdfind" || name == "rg" && within(k.home, real)) {
				return true
			}
		}
	}
	return here && !folder && slices.ContainsFunc(dirs, func(d string) bool { return k.under(followLinks(d, 0)) })
}

func joinedShort(words []shellWord) (s string) {
	for _, w := range words {
		if strings.HasPrefix(w.text, "-") && !strings.HasPrefix(w.text, "--") {
			s += w.text[1:]
		}
	}
	return s
}

// sought reports whether the names that find looks for can lead to one of the
// files.
func (k *ownKeys) sought(words []shellWord) bool {
	var names []string
	for i, w := range words {
		if w.text == "!" || w.text == "-not" {
			return true
		}
		if (w.text == "-name" || w.text == "-iname") && i+1 < len(words) {
			names = append(names, strings.ToLower(words[i+1].text))
		}
	}
	return len(names) == 0 || slices.ContainsFunc(names, func(n string) bool {
		return slices.ContainsFunc(k.files, func(f string) bool {
			return slices.ContainsFunc(strings.Split(strings.ToLower(filepath.ToSlash(f)), "/"), func(part string) bool {
				ok, err := path.Match(n, part)
				return ok || err != nil
			})
		})
	})
}

// permitKeys lets the person decide about one command or file that keysWhy is
// true of. Nil approves this one call; no rule, hook or mode does.
func (e *EngineImpl) permitKeys(ctx context.Context, cfg *Config, class permClass, tool, detail string) *toolResult {
	no := func(because string) *toolResult {
		r := errorResult("%s, which always needs the user's approval, and %s. Nothing was read. Do not try to get at the keys another way. If you search a large folder, leave out %s.", keysWhy, because, filepath.Base(config.Home()))
		r.refused = true
		return &r
	}
	mode := effectiveMode(cfg)
	if mode == core.PermDontAsk {
		return no("don't ask mode never asks")
	}
	if r, done := e.permissionHook(ctx, cfg, true, ""); done && r != nil {
		return r
	}
	if name := promptToolName(cfg); name != "" && mode != core.PermAuto {
		return e.askPromptTool(ctx, cfg, name, class, tool, detail)
	}
	if taskFlag(cfg, UnattendedKey) {
		return no("nobody is asked in the background")
	}
	what := detail
	if class != permExec {
		what = "Read " + detail
	}
	r, _ := e.askOnce(ctx, cfg, onceQuestion{action: "own_keys", header: "Stored keys", refuse: no,
		text: visibleCommand(what) + "\n\n" + keysWhy + " (in " + visibleCommand(config.Home()) + "). What it reads goes to the model."})
	return r
}
