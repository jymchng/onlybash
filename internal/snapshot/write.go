package snapshot

import (
	"bufio"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

const (
	modeExec = "100755"
	modeLink = "120000"
)

// Why one file could not be written. Everything else goes on.
var (
	errChanged = errors.New("it changed while the files were being restored")
	errNotGit  = errors.New("it lies in a git folder")
)

func hasGitDir(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}

// blocked says what stands in the way of putting rel back, when it is
// something no snapshot holds and force must not override. gone are the
// files that are deleted before anything is written.
func blocked(root *os.Root, rel string, now entry, gone map[string]bool) string {
	if hasGitDir(rel) {
		return ReasonNested
	}
	parts := strings.Split(rel, "/")
	for i := 1; i < len(parts); i++ {
		dir := strings.Join(parts[:i], "/")
		fi, err := root.Lstat(filepath.FromSlash(dir))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "" // nothing there
		case err != nil:
			return ReasonUnreadable
		case !fi.IsDir() && gone[dir]:
			return ""
		case fi.Mode()&fs.ModeSymlink != 0:
			return ReasonSymlinkParent
		case !fi.IsDir():
			return ReasonNotCaptured
		}
		if _, err := root.Lstat(filepath.FromSlash(dir + "/.git")); err == nil {
			return ReasonNested
		}
	}
	if !now.absent() {
		return "" // the safety snapshot has it; checked again before the write
	}
	fi, err := root.Lstat(filepath.FromSlash(rel))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ""
	case err != nil:
		return ReasonUnreadable
	case fi.IsDir() && onlyGone(root, rel, gone):
		return ""
	}
	return ReasonNotCaptured
}

// onlyGone reports whether the folder dir holds nothing but files that are
// about to be deleted.
func onlyGone(root *os.Root, dir string, gone map[string]bool) bool {
	ok := true
	err := fs.WalkDir(root.FS(), dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !gone[name] {
			ok = false
			return fs.SkipAll
		}
		return nil
	})
	return err == nil && ok
}

// hasher is git's blob hash for object ids as long as oid.
func hasher(oid string, size int64) hash.Hash {
	var h hash.Hash
	if len(oid) == 64 {
		h = sha256.New()
	} else {
		h = sha1.New()
	}
	fmt.Fprintf(h, "blob %d\x00", size)
	return h
}

// holds checks that a file is still what the safety snapshot recorded, and
// returns its file info (nil for an absent one).
func holds(root *os.Root, name string, want entry) (fs.FileInfo, error) {
	fi, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		if want.absent() {
			return nil, nil
		}
		return nil, errChanged
	}
	if err != nil {
		return nil, err
	}
	if want.absent() {
		return nil, errChanged
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		link, err := root.Readlink(name)
		if err != nil {
			return nil, err
		}
		h := hasher(want.OID, int64(len(link)))
		_, _ = io.WriteString(h, link)
		if want.Mode != modeLink || hex.EncodeToString(h.Sum(nil)) != want.OID {
			return nil, errChanged
		}
		return fi, nil
	}
	if !fi.Mode().IsRegular() || want.Mode == modeLink {
		return nil, errChanged
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := hasher(want.OID, fi.Size())
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	if hex.EncodeToString(h.Sum(nil)) != want.OID {
		return nil, errChanged
	}
	return fi, nil
}

// unchanged is the cheap second look right before a file is replaced.
func unchanged(root *os.Root, name string, was fs.FileInfo) error {
	fi, err := root.Lstat(name)
	if was == nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return errChanged
	}
	if err != nil || !os.SameFile(fi, was) || fi.Size() != was.Size() || !fi.ModTime().Equal(was.ModTime()) || fi.Mode() != was.Mode() {
		return errChanged
	}
	return nil
}

// write puts the steps on disk: deletions first, then the folders they left
// empty, then contents. It returns the steps that were done; the rest are in
// res.Failed. The caller holds the store.
func (m *Manager) write(ctx context.Context, s *store, p *project, target string, steps []step, res *Result) ([]step, error) {
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return nil, errs.Errorf("open project folder: %w", err)
	}
	defer root.Close()
	var done, puts, dels []step
	for _, x := range steps {
		if x.target.absent() {
			dels = append(dels, x)
		} else {
			puts = append(puts, x)
		}
	}
	fail := func(x step, err error) {
		reason := err.Error()
		if cut := (*disk.CutError)(nil); errors.As(err, &cut) {
			res.Failed = append(res.Failed, PathReason{p.rel(x.path), reason})
			return
		}
		if why, remedy := disk.Why(err); why != "" {
			res.Failed = append(res.Failed, PathReason{p.rel(x.path), why + "; " + remedy})
			return
		}
		var pe *fs.PathError
		if errors.As(err, &pe) {
			reason = pe.Err.Error()
		}
		res.Failed = append(res.Failed, PathReason{p.rel(x.path), reason})
	}
	ok := func(x step) {
		done = append(done, x)
		res.done(p, x)
	}

	parents := map[string]bool{}
	for _, x := range dels {
		rel := p.rel(x.path)
		if err := remove(root, rel, x.now); err != nil {
			fail(x, err)
			continue
		}
		ok(x)
		for d := path.Dir(rel); d != "."; d = path.Dir(d) {
			parents[d] = true
		}
	}
	if len(parents) > 0 {
		out, _, err := s.call(ctx, "", true, nil, nil, "ls-tree", "-r", "-d", "-z", "--name-only", target)
		if err == nil {
			for _, d := range splitZ(out) {
				delete(parents, p.rel(d))
			}
			dirs := make([]string, 0, len(parents))
			for d := range parents {
				dirs = append(dirs, d)
			}
			sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
			for _, d := range dirs {
				// Only an empty folder goes; one with anything in it stays.
				if fi, err := root.Lstat(filepath.FromSlash(d)); err == nil && fi.IsDir() {
					_ = root.Remove(filepath.FromSlash(d))
				}
			}
		}
	}
	if len(puts) == 0 {
		return done, nil
	}
	blobs, err := m.openBlobs(ctx, s)
	if err != nil {
		for _, x := range puts {
			fail(x, err)
		}
		return done, nil
	}
	defer blobs.close()
	for _, x := range puts {
		if err := put(root, blobs, p.rel(x.path), x, m.swap); err != nil {
			fail(x, err)
			continue
		}
		ok(x)
	}
	return done, nil
}

// realParents checks that every folder above rel is a folder, not a
// symlink; os.Root already keeps anything from leaving the project.
func realParents(root *os.Root, rel string, create bool) error {
	parts := strings.Split(rel, "/")
	for i := 1; i < len(parts); i++ {
		dir := filepath.FromSlash(strings.Join(parts[:i], "/"))
		fi, err := root.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) && create {
			if err = root.Mkdir(dir, 0o777); err == nil {
				continue
			}
		}
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return errors.New("a folder on the way is not a folder any more")
		}
	}
	return nil
}

func remove(root *os.Root, rel string, now entry) error {
	if hasGitDir(rel) {
		return errNotGit
	}
	if err := realParents(root, rel, false); err != nil {
		return err
	}
	name := filepath.FromSlash(rel)
	was, err := holds(root, name, now)
	if err != nil {
		return err
	}
	if err := unchanged(root, name, was); err != nil {
		return err
	}
	return root.Remove(name)
}

// swapFunc is disk.Swap.
type swapFunc func(d disk.Dir, tmp, name string, mode *fs.FileMode) error

// put writes one file: to a temporary name beside it, which then takes its
// place, and only while the file is still what the safety snapshot holds.
func put(root *os.Root, blobs *blobReader, rel string, x step, swap swapFunc) (err error) {
	// Read first: the blob must leave the pipe whatever happens next.
	body, size, err := blobs.open(x.target.OID)
	if err != nil {
		return err
	}
	defer func() {
		if derr := blobs.done(); err == nil {
			err = derr
		}
	}()
	if hasGitDir(rel) {
		return errNotGit
	}
	if err := realParents(root, rel, true); err != nil {
		return err
	}
	name := filepath.FromSlash(rel)
	was, err := holds(root, name, x.now)
	if err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(name), ".onlybash-restore-"+randomHex(6))
	defer func() {
		if err != nil {
			_ = root.Remove(tmp)
		}
	}()
	h := hasher(x.target.OID, size)
	body = io.TeeReader(body, h)
	if x.target.Mode == modeLink {
		link, err := io.ReadAll(body)
		if err != nil {
			return err
		}
		if err := root.Symlink(string(link), tmp); err != nil {
			return err
		}
	} else if err := writeTemp(root, tmp, body, was, x.target.Mode == modeExec); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != x.target.OID {
		return errors.New("the stored content is damaged")
	}
	if err := unchanged(root, name, was); err != nil {
		return err
	}
	if x.target.Mode == modeLink || was == nil || !was.Mode().IsRegular() {
		return root.Rename(tmp, name)
	}
	err = swap(root, tmp, name, restoredMode(was, x.target.Mode == modeExec))
	_ = root.Remove(tmp) // left when the file was written in place
	return err
}

// restoredMode is the permissions of the file that is there with the target's
// executable bit, the only one git records.
func restoredMode(was fs.FileInfo, exec bool) *fs.FileMode {
	if !posixModes() {
		return nil
	}
	mode := was.Mode().Perm() &^ 0o111
	if exec {
		mode |= (mode & 0o444) >> 2
	}
	return &mode
}

// writeTemp writes a regular file with the usual permissions, or for the
// owner only when it gets those of the file it will replace.
func writeTemp(root *os.Root, tmp string, body io.Reader, was fs.FileInfo, exec bool) error {
	perm := fs.FileMode(0o666)
	if exec {
		perm = 0o777
	}
	if was != nil && was.Mode().IsRegular() {
		perm = 0o600
	}
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// blobReader streams blobs from one git cat-file --batch.
type blobReader struct {
	in     io.WriteCloser
	out    *bufio.Reader
	body   *io.LimitedReader
	cancel context.CancelFunc
	wait   func() error
	dead   error
}

func (m *Manager) openBlobs(ctx context.Context, s *store) (*blobReader, error) {
	ctx, cancel := context.WithCancel(ctx)
	c := gitCall{dir: s.path, args: []string{"--git-dir=" + s.path, "cat-file", "--batch"}}
	s.mu.Lock()
	if s.alternes != "" {
		c.env = []string{"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + quoteAlternate(s.alternes)}
	}
	s.mu.Unlock()
	cmd, _ := m.command(ctx, c)
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, errs.Errorf("git cat-file: %w", err)
	}
	return &blobReader{in: in, out: bufio.NewReaderSize(out, 64<<10), cancel: cancel, wait: cmd.Wait}, nil
}

func (b *blobReader) open(oid string) (io.Reader, int64, error) {
	if b.dead != nil {
		return nil, 0, b.dead
	}
	if _, err := io.WriteString(b.in, oid+"\n"); err != nil {
		b.dead = errs.Errorf("git cat-file: %w", err)
		return nil, 0, b.dead
	}
	line, err := b.out.ReadString('\n')
	if err != nil {
		b.dead = errs.Errorf("git cat-file: %w", err)
		return nil, 0, b.dead
	}
	f := strings.Fields(line)
	if len(f) != 3 || f[1] != "blob" {
		return nil, 0, errors.New("git no longer has the old content")
	}
	size, err := strconv.ParseInt(f[2], 10, 64)
	if err != nil {
		b.dead = errs.Errorf("git cat-file: %w", err)
		return nil, 0, b.dead
	}
	b.body = &io.LimitedReader{R: b.out, N: size}
	return b.body, size, nil
}

// done reads past what is left of the current blob.
func (b *blobReader) done() error {
	_, err := io.Copy(io.Discard, b.body)
	if err == nil && b.body.N > 0 {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		_, err = b.out.Discard(1) // the newline after it
	}
	if err != nil {
		b.dead = errs.Errorf("git cat-file: %w", err)
	}
	return b.dead
}

func (b *blobReader) close() {
	_ = b.in.Close()
	b.cancel()
	_ = b.wait()
}
