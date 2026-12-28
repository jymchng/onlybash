package sandbox

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// AskPath is a path that commands cannot use until the person allows it
// (settings sandbox.filesystem.ask).
type AskPath struct {
	Path  string
	Write bool // closed for writing only
	// Reason, File and Session are config.ClosedPath's, for the question.
	Reason, File string
	Session      bool
	// Lenient entries, a project's, are left out when they cannot be
	// enforced, and never stop a command from running.
	Lenient bool
}

// closeAsked closes what c.Ask names. Unlike filesystem.denyRead it leaves
// the folders commands work in readable, and closes what a writable folder
// inside it would open.
func (b *planner) closeAsked() error {
	var own []string
	for _, d := range append([]string{b.c.Workspace}, b.c.ExtraDirs...) {
		if real, _, exists, err := realPath(d); err == nil && exists {
			own = append(own, real)
		}
	}
	readable := slices.Clone(own)
	for _, p := range b.c.AllowRead {
		if real, links, exists, err := realPath(p); err == nil && exists && b.trustLinks(links) == nil {
			readable = append(readable, real)
		}
	}
	for _, a := range b.c.Ask {
		real, links, exists, err := realPath(a.Path)
		if errors.Is(err, fs.ErrPermission) || err == nil && !exists && (a.Lenient || b.inherited(real) != AccessWrite) {
			continue // out of a command's reach, or closed as soon as it is there
		}
		if err == nil {
			err = b.trustLinks(links)
		}
		if err == nil && !exists {
			err = errs.Errorf("sandbox: %s does not exist, and a missing path in a writable folder cannot be protected; create it or remove the entry", a.Path)
		}
		if err != nil && !(a.Lenient && exists) {
			if a.Lenient {
				continue
			}
			return errs.Errorf("filesystem.ask: %w", err)
		}
		closed := AccessHidden
		if a.Write || slices.Contains(readable, real) {
			closed = AccessRead
		}
		for _, root := range b.roots {
			if root == real || !within(real, root) {
				continue
			}
			if slices.Contains(own, root) {
				b.set(root, AccessRead)
			} else {
				b.set(root, closed)
			}
		}
		b.set(real, closed)
		if closed == AccessHidden {
			for _, d := range own {
				if within(real, d) {
					b.open(d)
				}
			}
			b.asked[real] = true
		}
	}
	return nil
}

// refusals are how programs say that a file is closed to them.
var refusals = []string{"permission denied", "operation not permitted", "read-only file system", "eacces", "eperm", "erofs", "can't cd to"}

// noFile is what they say of a file in a closed folder that is still passed
// through, because the folder a command works in lies in it.
const noFile = "no such file"

// NamesClosed returns the paths of closed that a line of a command's output
// names together with a refusal. dir is the folder the command ran in.
func NamesClosed(closed []string, dir, output string) []string {
	if len(closed) == 0 {
		return nil
	}
	names := make([][]string, len(closed)) // as written, and without links
	for i, p := range closed {
		names[i] = []string{p}
		if real, err := filepath.EvalSymlinks(p); err == nil && real != p {
			names[i] = append(names[i], real)
		}
	}
	var out []string
	for line := range strings.SplitSeq(output, "\n") {
		low := strings.ToLower(line)
		refused := slices.ContainsFunc(refusals, func(r string) bool { return strings.Contains(low, r) })
		if len(line) > 16<<10 || !refused && !strings.Contains(low, noFile) {
			continue
		}
		words := strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(around, r) })
		for i, forms := range names {
			if slices.Contains(out, closed[i]) || slices.ContainsFunc(out, func(p string) bool {
				return slices.ContainsFunc(forms, func(f string) bool { return slices.Contains(names[slices.Index(closed, p)], f) })
			}) {
				continue // the same path, or the same by another name
			}
			if slices.ContainsFunc(forms, func(p string) bool {
				if refused && namedIn(line, p) {
					return true
				}
				if refused && within(p, dir) && !strings.Contains(low, "read-only file system") {
					return false // every relative name is in it
				}
				return slices.ContainsFunc(words, func(w string) bool {
					if !filepath.IsAbs(w) {
						w = filepath.Join(dir, w)
					} else if refused {
						return false // looked for above
					}
					if refused || !within(p, w) {
						return within(p, w)
					}
					_, err := os.Lstat(w) // it is there, so the sandbox hid it
					return err == nil && !within(dir, w)
				})
			}) {
				out = append(out, closed[i])
			}
		}
	}
	return out
}

// around are the characters that can stand next to a path in a message.
const around = " \t'\"`:,()[]‘’“”"

// namedIn reports whether line has path p, or one below it, in full.
func namedIn(line, p string) bool {
	for at := 0; ; {
		i := strings.Index(line[at:], p)
		if i < 0 {
			return false
		}
		start, end := at+i, at+i+len(p)
		before := start == 0 || strings.ContainsRune(around+"=", lastRune(line[:start]))
		after := end == len(line) || strings.ContainsRune(around+"/", firstRune(line[end:]))
		if before && after {
			return true
		}
		at = end
	}
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func lastRune(s string) (last rune) {
	for _, r := range s[max(0, len(s)-4):] {
		last = r
	}
	return last
}
