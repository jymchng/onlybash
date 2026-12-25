package worktree

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/termtext"
)

// inside is a folder of the settings, relative to the top of the repository
// and with slashes, or an error when it is not one.
func inside(name string) (string, error) {
	rel := path.Clean(filepath.ToSlash(strings.TrimSpace(name)))
	first, _, _ := strings.Cut(rel, "/")
	switch {
	case rel == "." || !filepath.IsLocal(filepath.FromSlash(rel)) || strings.ContainsAny(rel, "\n\x00") || rel[0] == '-':
		return "", errs.Errorf("it is not a folder in the repository")
	case strings.EqualFold(first, ".git") || rel == Dir || strings.HasPrefix(Dir+"/", rel+"/") || strings.HasPrefix(rel, Dir+"/"):
		return "", errs.Errorf("git or OnlyBash keeps its own files there")
	}
	return rel, nil
}

// link makes the folders of the checkout at top that names has appear in the
// new worktree at to, as links. One that is not there is left out. It returns
// what the person should know.
func link(ctx context.Context, top, to string, names []string) (notes []string) {
	for _, name := range names {
		if err := linkOne(ctx, top, to, name); err != nil {
			notes = append(notes, "Not linked into the new worktree: "+termtext.Printable(name)+" (worktree.symlinkDirectories): "+err.Error())
		}
	}
	return notes
}

func linkOne(ctx context.Context, top, to, name string) error {
	rel, err := inside(name)
	if err != nil {
		return err
	}
	from, at := filepath.Join(top, filepath.FromSlash(rel)), filepath.Join(to, filepath.FromSlash(rel))
	info, err := os.Stat(from)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || !real(top, rel) {
		return errs.Errorf("it is a file or a link, not a folder of its own")
	}
	if tracked, err := Git(ctx, top, "ls-files", "--", ":(literal)"+rel); err != nil || tracked != "" {
		return errs.Errorf("it has files that git tracks")
	}
	if _, err := Git(ctx, top, "check-ignore", "-q", "--", rel); err != nil {
		return errs.Errorf("git does not ignore it, so the link would count as a change")
	}
	if _, err := os.Lstat(at); err == nil {
		return errs.Errorf("the worktree has one already")
	}
	up := path.Dir(rel)
	if _, err := os.Lstat(filepath.Dir(at)); err != nil {
		return nil // not checked out: worktree.sparsePaths, or another commit
	}
	if up != "." && !real(to, up) {
		return errs.Errorf("%s is a link there", up)
	}
	if err := os.Symlink(from, at); err != nil {
		return err
	}
	// "node_modules/" in .gitignore is for folders, and a link is none.
	if _, err := Git(ctx, to, "check-ignore", "-q", "--", rel); err != nil {
		if err := exclude(ctx, top, "/"+rel); err != nil {
			_ = os.Remove(at)
			return err
		}
	}
	return nil
}

// real reports whether no part of rel below top is a link.
func real(top, rel string) bool {
	at := top
	for _, part := range strings.Split(rel, "/") {
		at = filepath.Join(at, part)
		if info, err := os.Lstat(at); err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

// exclude adds a pattern to the repository's info/exclude, which all its
// worktrees read. In the main checkout it changes nothing: what it names is
// ignored there.
func exclude(ctx context.Context, top, pattern string) error {
	file, err := Git(ctx, top, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return err
	}
	for _, c := range []string{`\`, "*", "?", "[", "!", "#", " "} {
		pattern = strings.ReplaceAll(pattern, c, `\`+c)
	}
	if info, err := os.Lstat(file); err == nil && !info.Mode().IsRegular() {
		return errs.Errorf("%s is not a file", file)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString("\n" + pattern + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// checkOut fills the new worktree at to: with the folders in names and the
// files at the top, or with everything when git cannot do that.
func checkOut(ctx context.Context, to string, names []string) (notes []string, err error) {
	args := []string{"sparse-checkout", "set", "--cone"}
	for _, name := range names {
		rel, err := inside(name)
		if err != nil {
			notes = append(notes, "Left out of worktree.sparsePaths: "+termtext.Printable(name)+": "+err.Error())
			continue
		}
		args = append(args, rel)
	}
	if len(args) > 3 {
		if _, err := Git(ctx, to, args...); err != nil {
			notes = append(notes, "The new worktree has all folders: worktree.sparsePaths needs git 2.25 or newer, and this git said: "+firstLine(err))
			_, _ = Git(ctx, to, "sparse-checkout", "disable")
		}
	}
	_, err = Git(ctx, to, "checkout", "-q")
	return notes, err
}

func firstLine(err error) string {
	line, _, _ := strings.Cut(err.Error(), "\n")
	return termtext.Printable(line)
}
