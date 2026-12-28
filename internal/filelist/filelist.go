// Package filelist lists a project's files without the ignored ones: from git
// in a work tree, elsewhere by a walk that honours .gitignore files.
package filelist

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
)

// Git asks git for the work tree's tracked and untracked, not ignored files
// below root, optionally only those matching pathspecs. ok is false outside
// a git work tree or without git.
func Git(ctx context.Context, root string, pathspecs ...string) (files []string, ok bool) {
	// The repository's configuration must not name a program to start.
	args := []string{"-C", root, "-c", "core.fsmonitor=false", "ls-files", "-co", "--exclude-standard", "-z", "--"}
	cmd := exec.CommandContext(ctx, "git", append(args, pathspecs...)...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) > 0 {
			files = append(files, string(p))
		}
	}
	return files, true
}

// Ignored reports whether git leaves path, below root, out of the project.
func Ignored(ctx context.Context, root, path string) bool {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "-c", "core.fsmonitor=false", "check-ignore", "-q", "--", path)
	cmd.WaitDelay = time.Second
	return cmd.Run() == nil
}

// Walk lists files under root outside git, skipping dot directories,
// node_modules, vendor and what .gitignore files exclude. It stops after
// maxFiles files, after maxEntries files and directories (0: no limit), or
// when ctx ends.
func Walk(ctx context.Context, root string, maxFiles, maxEntries int) []string {
	return walk(ctx, root, maxFiles, maxEntries, true)
}

// All lists files under root, ignored ones too, without git's own folder. It
// stops after maxFiles, or when ctx ends.
func All(ctx context.Context, root string, maxFiles int) []string {
	return walk(ctx, root, maxFiles, 0, false)
}

func walk(ctx context.Context, root string, maxFiles, maxEntries int, ignore bool) []string {
	var files []string
	entries := 0
	ignores := map[string]*gitignore{}
	ignored := func(rel string, dir bool) bool {
		// Rules of every .gitignore from the root down to the path's parent.
		parts := strings.Split(rel, "/")
		for i := 0; i < len(parts); i++ {
			base := strings.Join(parts[:i], "/")
			if g := ignores[base]; g != nil && g.match(strings.Join(parts[i:], "/"), dir) {
				return true
			}
		}
		return false
	}
	load := func(dirRel, abs string) {
		if data, err := disk.ReadRegular(filepath.Join(abs, ".gitignore"), 1<<20); ignore && err == nil {
			ignores[dirRel] = parseGitignore(string(data))
		}
	}
	load("", root)
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil || p == root {
			return nil
		}
		if entries++; maxEntries > 0 && entries > maxEntries {
			return filepath.SkipAll
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || ignore && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || ignored(rel, true)) {
				return filepath.SkipDir
			}
			load(rel, p)
			return nil
		}
		if ignored(rel, false) {
			return nil
		}
		files = append(files, rel)
		if len(files) >= maxFiles {
			return filepath.SkipAll
		}
		return nil
	})
	return files
}

// gitignore is the common subset of .gitignore: globs, "**", a leading "/"
// anchoring to the file's folder, a trailing "/" for directories only, and
// "!" re-including. The last matching rule wins.
type gitignore struct{ rules []ignoreRule }

type ignoreRule struct {
	pattern  string
	negate   bool
	dirOnly  bool
	anchored bool
}

func parseGitignore(text string) *gitignore {
	g := &gitignore{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		r := ignoreRule{}
		if strings.HasPrefix(line, "!") {
			r.negate, line = true, line[1:]
		}
		line = strings.TrimRight(line, " ")
		if strings.HasSuffix(line, "/") {
			r.dirOnly, line = true, strings.TrimSuffix(line, "/")
		}
		if strings.HasPrefix(line, "/") {
			r.anchored, line = true, line[1:]
		} else if strings.Contains(line, "/") {
			r.anchored = true
		}
		r.pattern = line
		g.rules = append(g.rules, r)
	}
	return g
}

// match reports whether rel (relative to the .gitignore's folder) is
// ignored.
func (g *gitignore) match(rel string, dir bool) bool {
	out := false
	for _, r := range g.rules {
		if r.dirOnly && !dir {
			continue
		}
		var hit bool
		if r.anchored {
			hit = globMatch(r.pattern, rel)
		} else {
			hit = globMatch(r.pattern, path.Base(rel))
		}
		if hit {
			out = !r.negate
		}
	}
	return out
}

// Match reports whether the whole of name matches pattern: path.Match with
// "**" for any number of folders.
func Match(pattern, name string) bool { return globMatch(pattern, name) }

// globMatch is path.Match with "**" matching any number of folders.
func globMatch(pattern, name string) bool {
	if !strings.Contains(pattern, "**") {
		ok, _ := path.Match(pattern, name)
		return ok
	}
	parts := strings.SplitN(pattern, "**", 2)
	prefix, suffix := strings.TrimSuffix(parts[0], "/"), strings.TrimPrefix(parts[1], "/")
	segs := strings.Split(name, "/")
	for i := 0; i <= len(segs); i++ {
		head := strings.Join(segs[:i], "/")
		if prefix != "" {
			if ok, _ := path.Match(prefix, head); !ok {
				continue
			}
		}
		for j := i; j <= len(segs); j++ {
			tail := strings.Join(segs[j:], "/")
			if suffix == "" || globMatch(suffix, tail) {
				return true
			}
		}
	}
	return false
}
