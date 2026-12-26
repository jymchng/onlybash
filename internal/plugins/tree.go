package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// File is one regular file of a plugin.
type File struct {
	Size   int64  `json:"size"`
	Exec   bool   `json:"exec,omitempty"`
	SHA256 string `json:"sha256"`
}

// Tree is a plugin's folder: its regular files, by slash-separated path.
// Components are found in Files only, never by looking at the disk, so
// something added later is not picked up.
type Tree struct {
	Root  string
	Files map[string]File
	// Skipped names what was left out: symlinks, submodules, odd files.
	Skipped []string
}

// Hash identifies the content: every path, executable bit and file hash.
func (t *Tree) Hash() string {
	h := sha256.New()
	fmt.Fprint(h, "onlybash-plugin-v1\n")
	for _, p := range t.paths() {
		f := t.Files[p]
		fmt.Fprintf(h, "%s\x00%t\x00%s\n", p, f.Exec, f.SHA256)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func (t *Tree) paths() []string {
	out := make([]string, 0, len(t.Files))
	for p := range t.Files {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func (t *Tree) has(p string) bool { _, ok := t.Files[p]; return ok }

// hasDir reports whether any file is below dir ("." is the root).
//
//go:noinline
func (t *Tree) hasDir(dir string) bool {
	for p := range t.Files {
		if within(p, dir) {
			return true
		}
	}
	return false
}

//go:noinline
func within(p, dir string) bool { return dir == "." || strings.HasPrefix(p, dir+"/") }

// read returns a listed text file, checked against its hash so what is
// parsed is what was scanned.
func (t *Tree) read(p string) ([]byte, error) {
	f, ok := t.Files[p]
	if !ok {
		return nil, errs.Errorf("%s: %w", Clean(p), fs.ErrNotExist)
	}
	if f.Size > maxText {
		return nil, errs.Errorf("%s is larger than %d KiB", Clean(p), maxText>>10)
	}
	data, err := os.ReadFile(filepath.Join(t.Root, filepath.FromSlash(p)))
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != f.SHA256 {
		return nil, errs.Errorf("%s changed while it was read", Clean(p))
	}
	return data, nil
}

// verify reports the first file that is not as recorded.
func (t *Tree) verify() error {
	root, err := os.OpenRoot(t.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, p := range t.paths() {
		want := t.Files[p]
		st, err := root.Lstat(filepath.FromSlash(p))
		if err != nil || !st.Mode().IsRegular() || st.Size() != want.Size {
			return errs.Errorf("%s changed", Clean(p))
		}
		if sum, err := hashFile(root, p); err != nil || sum != want.SHA256 {
			return errs.Errorf("%s changed", Clean(p))
		}
	}
	if t.hasDir(binDir) { // on the PATH, where a file that was added counts too
		list, err := fs.ReadDir(root.FS(), binDir)
		if err != nil {
			return err
		}
		for _, f := range list {
			if p := binDir + "/" + f.Name(); !f.IsDir() && !t.has(p) {
				return errs.Errorf("%s was added", Clean(p))
			}
		}
	}
	return nil
}

func hashFile(root *os.Root, p string) (string, error) {
	f, err := root.Open(filepath.FromSlash(p))
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, MaxBytes+1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// budget enforces the size and count limits.
type budget struct {
	files int
	bytes int64
}

func (b *budget) add(size int64) error {
	b.files++
	b.bytes += size
	switch {
	case b.files > MaxFiles:
		return errs.Errorf("the plugin has more than %d files", MaxFiles)
	case size < 0 || b.bytes > MaxBytes:
		return errs.Errorf("the plugin is larger than %d MiB", MaxBytes>>20)
	}
	return nil
}

// safePath reports whether a path from a plugin may be written below its
// folder on every platform: relative, no "..", no .git, no odd characters.
func safePath(p string) bool {
	if p == "" || p != path.Clean(p) || strings.ContainsAny(p, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(p)) {
		return false
	}
	for _, el := range strings.Split(p, "/") {
		if strings.EqualFold(el, ".git") || strings.HasSuffix(el, ".") || strings.HasSuffix(el, " ") {
			return false
		}
	}
	return true
}

// Scan lists a folder's regular files with their hashes. Symlinks are not
// followed, and .git is ignored.
func Scan(ctx context.Context, root *os.Root) (*Tree, error) {
	t := &Tree{Root: root.Name(), Files: map[string]File{}}
	var b budget
	err := fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		switch {
		case p == ".":
			return nil
		case strings.EqualFold(d.Name(), ".git"):
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.Type()&fs.ModeSymlink != 0:
			t.Skipped = append(t.Skipped, p+" (symlink)")
			return nil
		case !safePath(p):
			t.Skipped = append(t.Skipped, p+" (unusable name)")
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.IsDir():
			return nil
		case !d.Type().IsRegular():
			t.Skipped = append(t.Skipped, p+" (not a regular file)")
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		if err := b.add(st.Size()); err != nil {
			return err
		}
		sum, err := hashFile(root, p)
		if err != nil {
			return err
		}
		t.Files[p] = File{Size: st.Size(), Exec: st.Mode()&0o111 != 0, SHA256: sum}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// ScanDir is Scan for a path.
func ScanDir(ctx context.Context, dir string) (*Tree, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return Scan(ctx, root)
}

// writeFile creates p below root; it never overwrites.
func writeFile(root *os.Root, p string, exec bool, r io.Reader, size int64) error {
	name := filepath.FromSlash(p)
	if dir := filepath.Dir(name); dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	mode := os.FileMode(0o644)
	if exec {
		mode = 0o755
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n != size {
		err = errors.New("size changed while copying")
	}
	if err != nil {
		return errs.Errorf("%s: %w", Clean(p), err)
	}
	return nil
}

// copyTree copies the regular files of src into the empty folder dst.
func copyTree(ctx context.Context, src *os.Root, dst string) (skipped []string, err error) {
	t, err := Scan(ctx, src)
	if err != nil {
		return nil, err
	}
	out, err := os.OpenRoot(dst)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	for _, p := range t.paths() {
		if err := func() error {
			f, err := src.Open(filepath.FromSlash(p))
			if err != nil {
				return err
			}
			defer f.Close()
			return writeFile(out, p, t.Files[p].Exec, f, t.Files[p].Size)
		}(); err != nil {
			return nil, err
		}
	}
	return t.Skipped, nil
}
