package runtime

import (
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

// commandWrite is one file a line writes.
type commandWrite struct {
	name  string   // as written
	paths []string // where it may be, absolute; none when nobody can tell
}

// commandWrites are the files the redirections and tee commands of a line
// write. Without a file behind them are /dev/null and descriptors.
func commandWrites(line, root string) []commandWrite {
	cmds := readCommands(line)
	dirs, lost := foldersOf(cmds, root)
	var out []commandWrite
	add := func(w shellWord) {
		p := w.text
		if !w.open && slices.Contains([]string{"/dev/null", "/dev/stdout", "/dev/stderr"}, p) {
			return
		}
		if !w.quoted {
			p = expandHome(p)
		}
		p, abs, ok := nativePath(p)
		cw := commandWrite{name: w.text}
		switch {
		case w.open || p == "" || !ok || !w.quoted && strings.HasPrefix(p, "~"):
			cw.name = ""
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
				add(r.target)
			}
		}
		if len(c.words) > 0 && filepath.Base(c.words[0].text) == "tee" {
			files, _ := operands(c.words[1:], false)
			for _, w := range files {
				add(w)
			}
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
	b := &writesBlocked{names: map[string][]string{}}
	for _, w := range commandWrites(line, cfg.Workspace) {
		why := ""
		if len(w.paths) == 0 {
			why = whyUnknown
		}
		for _, p := range w.paths {
			if y := whyNotWrite(cfg, mode, p); why == "" || y == whyProtected || y == whyOutside && why == whyMode {
				why = y
			}
		}
		if why == "" {
			continue
		}
		if len(w.paths) == 0 && w.name != "" {
			why = whyFolder
		}
		b.unknown = b.unknown || len(w.paths) == 0
		b.protected = b.protected || why == whyProtected
		if name := visibleCommand(w.name); !slices.Contains(b.names[why], name) {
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
	var out []string
	for _, why := range []string{whyOutside, whyProtected, whyFolder, whyMode} {
		if n := b.names[why]; len(n) > 0 {
			out = append(out, strings.Join(n, ", ")+" ("+why+")")
		}
	}
	if len(b.names[whyUnknown]) > 0 {
		out = append(out, whyUnknown)
	}
	return "The command is allowed, but not writing to " + strings.Join(out, " and ") + "."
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
	return r != nil && slices.ContainsFunc(r.allows(), func(rule string) bool {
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
