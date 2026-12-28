package worktree

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
)

// includeFile names, as .gitignore does, ignored files that new worktrees get
// a copy of.
const includeFile = ".worktreeinclude"

// copyIncluded copies the files at top that includeFile names, and that git
// ignores, to the worktree at to. It returns how many it could not copy, and
// why.
func copyIncluded(ctx context.Context, top, to string) (failed int, why error) {
	info, err := os.Lstat(filepath.Join(top, includeFile))
	if err != nil || !info.Mode().IsRegular() {
		return 0, nil
	}
	data, err := disk.ReadRegular(filepath.Join(top, includeFile), 1<<20)
	if err != nil {
		return 1, err
	}
	names, err := included(ctx, top, strings.Split(string(data), "\n"))
	if err != nil {
		return 1, err
	}
	if len(names) == 0 {
		return 0, nil
	}
	// Roots: a link in the repository leads to no file outside it.
	from, err := os.OpenRoot(top)
	if err != nil {
		return 1, err
	}
	defer from.Close()
	in, err := os.OpenRoot(to)
	if err != nil {
		return 1, err
	}
	defer in.Close()
	for _, name := range names {
		if err := copyFile(from, in, filepath.FromSlash(name)); err != nil {
			if failed++; why == nil {
				why = err
			}
		}
	}
	return failed, why
}

// included are the files that patterns name and git ignores.
func included(ctx context.Context, top string, patterns []string) ([]string, error) {
	patterns = slices.DeleteFunc(patterns, func(p string) bool {
		return strings.TrimSpace(p) == "" || p[0] == '#'
	})
	for i, p := range patterns {
		patterns[i] = strings.TrimSuffix(p, "\r")
	}
	if !slices.ContainsFunc(patterns, func(p string) bool { return p[0] != '!' }) {
		return nil, nil
	}
	list := func(args ...string) ([]string, error) {
		out, err := Git(ctx, top, append([]string{"ls-files", "-z", "--others", "--ignored"}, args...)...)
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(strings.Split(out, "\x00"), func(n string) bool {
			return n == "" || strings.HasPrefix(n, Dir+"/")
		}), nil
	}
	matching := func(patterns []string, in string) ([]string, error) {
		var args []string
		for _, p := range patterns {
			args = append(args, "--exclude="+p)
		}
		return list(append(args, "--", in)...)
	}
	ignored, err := list("--exclude-standard", "--directory")
	if err != nil {
		return nil, err
	}
	files, err := matching(patterns, ".")
	if err != nil {
		return nil, err
	}
	loose := map[string]bool{}
	var out []string
	for _, name := range ignored {
		dir, whole := strings.CutSuffix(name, "/")
		if !whole {
			loose[name] = true
			continue
		}
		// A pattern for any depth would find much in node_modules: it counts
		// in a folder that is ignored as a whole only when it names it.
		here := slices.DeleteFunc(slices.Clone(patterns), func(p string) bool { return !reaches(p, dir) })
		if !slices.ContainsFunc(here, func(p string) bool { return p[0] != '!' }) {
			continue
		}
		found, err := matching(here, ":(literal)"+dir)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	for _, name := range files {
		if loose[name] {
			out = append(out, name)
		}
	}
	return slices.DeleteFunc(out, func(n string) bool { return strings.HasSuffix(n, "/") }), nil
}

// reaches reports whether pattern finds files in dir, a folder that is
// ignored as a whole.
func reaches(pattern, dir string) bool {
	if pattern[0] == '!' {
		return true
	}
	first, any := strings.CutPrefix(pattern, "**/")
	if !any && strings.Contains(strings.TrimSuffix(strings.TrimSpace(pattern), "/"), "/") {
		return true // it says where
	}
	first, _, _ = strings.Cut(first, "/")
	return slices.ContainsFunc(strings.Split(dir, "/"), func(name string) bool {
		ok, err := path.Match(strings.TrimSpace(first), name)
		return ok && err == nil
	})
}

// copyFile copies a file, and leaves one that is there alone.
func copyFile(from, to *os.Root, name string) error {
	info, err := from.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	src, err := from.Open(name)
	if err != nil {
		return err
	}
	defer src.Close()
	if err := to.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	dst, err := to.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if os.IsExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	return err
}

func includeNote(failed int, why error) string {
	if failed == 0 {
		return ""
	}
	return fmt.Sprintf("Not copied to the new worktree: %d file(s) that %s names: %v", failed, includeFile, why)
}
