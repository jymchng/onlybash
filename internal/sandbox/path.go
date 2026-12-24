package sandbox

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// ResolvePath joins rel to root and rejects any result that escapes root,
// including through "..", absolute rel values and symlinks. It returns the
// cleaned absolute path. root itself must be non-empty.
func ResolvePath(root, rel string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errs.Errorf("resolve path: empty root")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", errs.Errorf("resolve path: root: %w", err)
	}
	absRoot = filepath.Clean(absRoot)

	if Rooted(rel) {
		return "", errs.Errorf("resolve path: absolute path %q escapes workspace: %w", rel, ErrDenied)
	}
	target := filepath.Clean(filepath.Join(absRoot, rel))
	if target != absRoot && !strings.HasPrefix(target, absRoot+string(os.PathSeparator)) {
		return "", errs.Errorf("resolve path: %q escapes workspace: %w", rel, ErrDenied)
	}

	// Resolve symlinks on the longest existing ancestor so that a symlink inside
	// the workspace pointing outside it cannot be used to escape.
	resolved, err := resolveExistingAncestor(target)
	if err != nil {
		return "", err
	}
	// The root may itself be reached through a link (macOS's /var) or a
	// short name (Windows' RUNNER~1).
	realRoot, err := resolveExistingAncestor(absRoot)
	if err != nil {
		return "", err
	}
	if !withinWorkspace(realRoot, resolved) {
		return "", errs.Errorf("resolve path: %q resolves outside workspace: %w", rel, ErrDenied)
	}
	return target, nil
}

// Rooted reports whether p does not start from the folder it is joined to.
// On Windows that includes "/etc" and "C:x", which filepath.IsAbs denies.
func Rooted(p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	return runtime.GOOS == "windows" && (filepath.VolumeName(p) != "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`))
}

// resolveExistingAncestor evaluates symlinks for the existing prefix of target
// and re-appends the non-existent suffix.
func resolveExistingAncestor(target string) (string, error) {
	existing := target
	var suffix []string
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", errs.Errorf("resolve path: %q: %w", target, ErrDenied)
		}
		suffix = append([]string{filepath.Base(existing)}, suffix...)
		existing = parent
	}
	real, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", errs.Errorf("resolve path: %w", err)
	}
	return filepath.Join(append([]string{real}, suffix...)...), nil
}

// withinWorkspace reports whether p is root or beneath it lexically.
func withinWorkspace(root, p string) bool {
	return p == root || strings.HasPrefix(p, root+string(os.PathSeparator))
}
