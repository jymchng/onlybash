package runtime

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
)

// permissions.blockReadsOutsideWorkingDirectories and …Writes…: nothing
// outside the project and the added folders is read or changed, in any mode.
// In a command this sees the files that path rules see (filesOf) and the
// folder that cd goes to; what a command must never reach is the sandbox's.

// outside refuses a command, or an edit of the path detail.
func (cfg *Config) outside(class permClass, detail string) *toolResult {
	if !cfg.BlockReads && !cfg.BlockWrites || class != permExec && class != permEdit {
		return nil
	}
	if class == permEdit {
		if !filepath.IsAbs(detail) {
			detail = filepath.Join(cfg.Workspace, detail)
		}
		if cfg.BlockWrites && !cfg.mayReach(detail, true) {
			return outsideResult(detail, true)
		}
		return nil
	}
	at := cfg.Workspace
	for _, c := range commandsInside(detail) {
		if len(c.words) > 0 && slices.Contains([]string{"cd", "pushd"}, c.words[0].text) {
			to, ok := cdTarget(c, at)
			if !ok {
				continue // not known, or back to where it was
			}
			if cfg.BlockReads && !cfg.mayReach(to, false) {
				return outsideResult(to, false)
			}
			at = to
			continue
		}
		c.words = expandGlobs(c.words, []string{at})
		for _, f := range filesOf([]simpleCommand{c}, at) {
			p := f.paths[len(f.paths)-1] // where its links lead
			if slices.Contains([]string{"/dev/null", "/dev/stdin", "/dev/stdout", "/dev/stderr", "/dev/tty"}, f.paths[0]) || strings.HasPrefix(f.paths[0], "/dev/fd/") {
				continue
			}
			if cfg.BlockWrites && f.write && !cfg.mayReach(p, true) {
				return outsideResult(p, true)
			}
			if cfg.BlockReads && f.read && !cfg.mayReach(p, false) {
				return outsideResult(p, false)
			}
		}
	}
	return nil
}

// cdTarget is the folder a cd in the folder at goes to.
func cdTarget(c simpleCommand, at string) (string, bool) {
	to := "~"
	for _, w := range c.words[1:] {
		if w.open || w.subst || w.text == "-" {
			return "", false
		}
		if strings.HasPrefix(w.text, "-") {
			continue
		}
		if to = w.text; w.quoted {
			to = "./" + to
			if filepath.IsAbs(w.text) {
				to = w.text
			}
		}
		break
	}
	to, abs, ok := nativePath(expandHome(to))
	if !ok {
		return "", false
	}
	if !abs {
		to = at + string(filepath.Separator) + to
	}
	return followLinks(to, 0), true
}

// mayReach reports whether the file is in a working folder, or one that
// OnlyBash itself needs. Settings files are never written: one of them could
// lift the block.
func (cfg *Config) mayReach(p string, write bool) bool {
	real := followLinks(p, 0)
	in := func(dir string) bool { return dir != "" && within(followLinks(dir, 0), real) }
	if write {
		name, folder := strings.ToLower(filepath.Base(real)), strings.ToLower(filepath.Base(filepath.Dir(real)))
		if (name == config.SettingsFile || name == config.LocalSettingsFile) && (folder == config.ProjectDir || folder == ".claude") {
			return false
		}
	}
	if in(cfg.Workspace) || slices.ContainsFunc(cfg.ExtraDirs, in) || cfg.AutoMemory != nil && in(cfg.AutoMemory.Dir) {
		return true
	}
	if write {
		return false
	}
	if cfg.StateDir != "" && in(filepath.Join(cfg.StateDir, "tool-output")) {
		return true
	}
	for i := range cfg.Skills {
		if in(cfg.Skills[i].Dir) {
			return true
		}
	}
	if in(config.ReceivedDir()) {
		return true
	}
	for _, home := range []string{config.Home(), expandHome("~/.claude")} {
		for _, name := range []string{"skills", "plugins", "rules", "agents", "commands", "CLAUDE.md", "AGENTS.md", "ONLYBASH.md"} {
			if in(filepath.Join(home, name)) {
				return true
			}
		}
	}
	return false
}

func outsideResult(p string, write bool) *toolResult {
	what, key := "Reading", "blockReadsOutsideWorkingDirectories"
	if write {
		what, key = "Writing", "blockWritesOutsideWorkingDirectories"
	}
	r := errorResult("%s %s is refused: the setting permissions.%s keeps you in the working folders. Do not try to get the same effect another way; the user can add a folder with /add-dir.", what, visibleCommand(p), key)
	r.why("outside", "path", visibleCommand(p), "setting", "permissions."+key)
	r.refused = true
	return &r
}
