package snapshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Limits bound what one snapshot may cost (PRD-059 §6).
type Limits struct {
	Files     int           // files in the project
	FileBytes int64         // one changed or new file
	NewFiles  int           // changed or new files in one snapshot
	NewBytes  int64         // their total size
	Time      time.Duration // git time for one snapshot
	Look      time.Duration // for one snapshot beside a command, which waits for it
	Prepare   time.Duration // git time for one in the background, after one took longer than Time
	Turns     int           // records kept per session
	StoreSize int64         // one project's store
	TotalSize int64         // all stores together
}

// DefaultLimits are the PRD's bounds.
func DefaultLimits() Limits {
	return Limits{
		Files: 100_000, FileBytes: 10 << 20, NewFiles: 10_000, NewBytes: 100 << 20,
		Time: 5 * time.Second, Look: 2 * time.Second, Prepare: 2 * time.Minute, Turns: 100, StoreSize: 1 << 30, TotalSize: 5 << 30,
	}
}

// restoreTime bounds the safety snapshot of a restore. A person is waiting
// for it, and without it nothing can be restored, so it gets longer than a
// turn's snapshot does.
const restoreTime = 30 * time.Second

// lockWait bounds the wait for another snapshot of the same project.
var lockWait = 15 * time.Second

// staleLock is the age past which an index.lock was left by a daemon that
// died: no git command of ours lives this long while it holds one.
const staleLock = 2 * restoreTime

// Skip reasons.
const (
	ReasonTooLarge   = "too_large"
	ReasonUnreadable = "unreadable"
	ReasonNotRegular = "not_regular"
	ReasonNested     = "nested_repository"
)

// Skipped is a path a snapshot could not cover. A path that ends in "/"
// stands for everything below it.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// state is one snapshot.
type state struct {
	Tree     string
	Excludes string // blob of the ignore rules from outside the project
	Skipped  []Skipped
	Nested   []string
}

// store is one project's private repository.
type store struct {
	m    *Manager
	key  string
	path string
	next *batch        // the snapshot that waits to begin; guarded by mu
	sem  chan struct{} // held by whoever uses the index

	mu       sync.Mutex
	off      string             // why the project is off for now
	slow     int                // snapshots that took too long
	bigHead  string             // the HEAD tree known to be over Limits.Files
	stopGC   context.CancelFunc // set while gc holds sem
	alternes string             // the object store it borrows from
	noLooks  time.Time          // until then no command is looked at (changes.go)

	// large are the files over Limits.FileBytes known to differ from the
	// index, as they were then: git need not read them again to say so.
	// Whoever holds sem uses it.
	large map[string]fileStamp

	// indexTime is the time doubt or trust gave the index file, and doubted
	// when doubt did, or zero. Whoever holds sem uses them.
	indexTime, doubted time.Time
}

// storeMeta remembers what a store belongs to.
type storeMeta struct {
	Root    string `json:"root"`
	Objects string `json:"objects,omitempty"`
}

func storeKey(root string) string {
	sum := sha256.Sum256([]byte(root))
	return hex.EncodeToString(sum[:])[:16]
}

var storeKeyRE = lazyregexp.New(`^[0-9a-f]{16}$`)

func (m *Manager) store(key string) *store {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.stores[key]
	if s == nil {
		s = &store{m: m, key: key, path: filepath.Join(m.dir, "snapshots", key+".git"), sem: make(chan struct{}, 1)}
		m.stores[key] = s
	}
	return s
}

// lock takes the store. Garbage collection gives way to it.
func (s *store) lock(ctx context.Context) error {
	deadline := time.NewTimer(lockWait)
	defer deadline.Stop()
	again := time.NewTicker(50 * time.Millisecond)
	defer again.Stop()
	for {
		select {
		case s.sem <- struct{}{}:
			return nil
		default:
		}
		s.mu.Lock()
		if s.stopGC != nil {
			s.stopGC()
		}
		s.mu.Unlock()
		select {
		case s.sem <- struct{}{}:
			return nil
		case <-again.C:
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("another snapshot of this project is still running")
		}
	}
}

func (s *store) unlock() { <-s.sem }

func (s *store) exists() bool {
	_, err := os.Stat(filepath.Join(s.path, "HEAD"))
	return err == nil
}

// call runs git on the store. borrow also shows it the project's objects;
// commands that write objects never borrow, because git would refresh the
// times of the project's own object files when it finds a match there.
func (s *store) call(ctx context.Context, worktree string, borrow bool, stdin []string, env []string, args ...string) (string, string, error) {
	full := []string{"--git-dir=" + s.path}
	dir := s.path
	if worktree != "" {
		full = append(full, "--work-tree="+worktree)
		dir = worktree
	}
	c := gitCall{dir: dir, args: append(full, args...), env: env}
	s.mu.Lock()
	alt := s.alternes
	s.mu.Unlock()
	if borrow && alt != "" {
		c.env = append(append([]string{}, env...), "GIT_ALTERNATE_OBJECT_DIRECTORIES="+quoteAlternate(alt))
	}
	if stdin != nil {
		c.stdin = joinZ(stdin)
	}
	return s.m.run(ctx, c)
}

// excludesPath holds the ignore rules git cannot see from the store.
//
//go:noinline
func (s *store) excludesPath() string { return filepath.Join(s.path, "excludes") }

func (s *store) excludesArg() string { return "core.excludesFile=" + s.excludesPath() }

// open creates the store when it is missing and points it at p.
func (s *store) open(ctx context.Context, p *project) error {
	if !s.exists() {
		if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
			return errs.Errorf("create snapshot store: %w", err)
		}
		tmp := s.path + ".new"
		if err := os.RemoveAll(tmp); err != nil {
			return errs.Errorf("create snapshot store: %w", err)
		}
		if err := os.Mkdir(tmp, 0o700); err != nil {
			return errs.Errorf("create snapshot store: %w", err)
		}
		args := []string{"init", "-q", "--bare", "--template=", "--object-format=" + p.format, tmp}
		if _, _, err := s.m.run(ctx, gitCall{dir: tmp, args: args}); err != nil {
			_ = os.RemoveAll(tmp)
			return errs.Errorf("create snapshot store: %w", err)
		}
		if err := s.configure(tmp); err != nil {
			_ = os.RemoveAll(tmp)
			return errs.Errorf("create snapshot store: %w", err)
		}
		if err := os.RemoveAll(s.path); err != nil {
			return errs.Errorf("create snapshot store: %w", err)
		}
		if err := disk.Rename(tmp, s.path); err != nil {
			return errs.Errorf("create snapshot store: %w", err)
		}
	}
	// A daemon that died left its lock; nobody else holds the store now.
	for _, name := range []string{"index.lock", "index.seed.lock"} {
		lock := filepath.Join(s.path, name)
		if fi, err := os.Stat(lock); err == nil && time.Since(fi.ModTime()) > staleLock {
			_ = os.Remove(lock)
		}
	}
	alt := ""
	if p.objects != "" && s.format() == p.format {
		alt = p.objects
	}
	meta, _ := json.Marshal(storeMeta{Root: p.Root, Objects: alt})
	if err := writeIfChanged(filepath.Join(s.path, "onlybash.json"), meta); err != nil {
		return err
	}
	s.mu.Lock()
	s.alternes = alt
	s.mu.Unlock()
	return writeIfChanged(s.excludesPath(), p.excludes)
}

// configure writes the store's config. The file is appended to what git
// init probed about the filesystem (file modes, symlinks, case).
func (s *store) configure(dir string) error {
	f, err := os.OpenFile(filepath.Join(dir, "config"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	cfg := "[gc]\n\tauto = 0\n[core]\n\thooksPath = " + os.DevNull +
		"\n\tautocrlf = false\n\tuntrackedCache = true\n\tlooseCompression = 1\n\tlongpaths = true\n"
	if runtime.GOOS != "windows" {
		// Names such as "git~1" are ordinary here.
		cfg += "\tprotectNTFS = false\n"
	}
	_, err = f.WriteString(cfg)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	info := filepath.Join(dir, "info")
	if err := os.MkdirAll(info, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(info, "attributes"), []byte("* -filter -text -ident -working-tree-encoding\n"), 0o600)
}

func (s *store) format() string {
	b, _ := disk.ReadFile(filepath.Join(s.path, "config"))
	if bytes.Contains(bytes.ToLower(b), []byte("objectformat = sha256")) {
		return "sha256"
	}
	return "sha1"
}

func writeIfChanged(path string, data []byte) error {
	if old, err := disk.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return writeFile(path, data)
}

// writeFile replaces path atomically, private to the user.
func writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = disk.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// snapshot records the project's files as a tree. The caller holds the
// lock. durable makes git flush the new objects to disk, for the snapshot
// that stands between a restore and lost work.
func (s *store) snapshot(ctx context.Context, p *project, budget time.Duration, durable bool) (*state, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	st, err := s.take(tctx, p, durable)
	if err != nil && tctx.Err() != nil {
		// git was killed: the lock it may have held is ours to remove.
		for _, name := range []string{"index.lock", "index.seed.lock", "index.seed"} {
			_ = os.Remove(filepath.Join(s.path, name))
		}
		if ctx.Err() == nil {
			return nil, errs.Errorf("%w (%s)", errTooSlow, budget)
		}
		return nil, ctx.Err()
	}
	return st, err
}

var errTooSlow = errors.New("the snapshot took too long")

func (s *store) take(ctx context.Context, p *project, durable bool) (*state, error) {
	start := time.Now()
	lim := s.m.limits
	s.mu.Lock()
	big := s.bigHead
	s.mu.Unlock()
	tooMany := errs.Errorf("the project has more than %d files", lim.Files)
	if big != "" && big == p.head {
		return nil, tooMany
	}
	if err := s.open(ctx, p); err != nil {
		return nil, err
	}
	index := filepath.Join(s.path, "index")
	if _, err := os.Stat(index); errors.Is(err, fs.ErrNotExist) {
		if err := s.seed(ctx, p); err != nil {
			return nil, err
		}
	}
	indexed, err := indexEntries(index)
	if err != nil {
		return nil, err
	}
	if indexed > lim.Files {
		s.mu.Lock()
		s.bigHead = p.head
		s.mu.Unlock()
		_ = os.Remove(index) // so a smaller HEAD is looked at afresh
		return nil, tooMany
	}
	// Written by git since: by a daemon that died, or one without doubt.
	if fi, err := os.Stat(index); err == nil && !fi.ModTime().Equal(s.indexTime) {
		if err := s.doubt(fi.ModTime().Add(-restoreTime)); err != nil {
			return nil, err
		}
	}
	// Also after an error: git may have written the index before it.
	defer func() {
		if fi, err := os.Stat(index); err == nil && !fi.ModTime().Equal(s.indexTime) {
			if err := s.doubt(start); err != nil {
				s.m.log.Warn("snapshot index", "store", s.key, "err", err)
			}
		}
	}()
	stale, err := s.dropMissing(ctx, p)
	if err != nil {
		return nil, err
	}

	var st *state
	for attempt := 0; ; attempt++ {
		st, err = s.update(ctx, p, stale, durable, tooMany)
		// A file that changed under git's hands fails the whole command;
		// look again once.
		var ge *gitError
		if err == nil || attempt > 0 || ctx.Err() != nil || !errors.As(err, &ge) {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	// Trees go to the store itself, whole: --missing-ok because the blobs of
	// unchanged files are borrowed.
	fi, err := os.Stat(index)
	if err != nil {
		return nil, err
	}
	same := fi.ModTime().Equal(s.indexTime)
	out, _, err := s.call(ctx, p.Root, false, nil, durableEnv(durable), "write-tree", "--missing-ok")
	if err != nil {
		return nil, err
	}
	if same {
		// Newer git writes the index again even when it has the trees already.
		// Its files are as they were, so its time still holds.
		if err := s.setIndexTime(s.indexTime); err != nil {
			return nil, err
		}
	}
	st.Tree = strings.TrimSpace(out)
	if err := s.trust(start); err != nil {
		return nil, err
	}
	if len(p.excludes) > 0 {
		out, _, err := s.call(ctx, "", false, nil, nil, "hash-object", "-w", "--no-filters", s.excludesPath())
		if err != nil {
			return nil, err
		}
		st.Excludes = strings.TrimSpace(out)
	}
	return st, nil
}

// clockSlack is how far a file's time may be off: clocks step back, and some
// filesystems count in two seconds.
const clockSlack = 2 * time.Second

// doubt makes git compare the contents of the files that may have been
// edited since it last looked without a new time or size to show for it.
//
// git takes a file for unchanged when its size and time, in whole seconds,
// are those in the index, unless the time is not before that of the index
// file itself; then it compares contents ("racy git"). That relies on an
// edit never getting a time before the index's. It can: the clock steps back,
// the project is on a disk of another machine, or the edit is made after git
// looked and before it writes the index. So the index gets a time just before
// its newest file's and before start, when the look began.
func (s *store) doubt(start time.Time) error {
	index := filepath.Join(s.path, "index")
	newest, err := newestEntry(index, s.format(), time.Now())
	if err != nil {
		return err
	}
	if newest.IsZero() || start.Before(newest) {
		newest = start
	}
	if err := s.setIndexTime(newest.Add(-clockSlack)); err != nil {
		return err
	}
	s.doubted = time.Now()
	return nil
}

// trust ends doubt after a look that began at start, once an edit can no
// longer get the time of a file in the index. An unchanged project is then
// not read again.
func (s *store) trust(start time.Time) error {
	if s.doubted.IsZero() || start.Sub(s.doubted) < clockSlack {
		return nil
	}
	fi, err := os.Stat(filepath.Join(s.path, "index"))
	if err != nil {
		return err
	}
	if !fi.ModTime().Equal(s.indexTime) {
		return nil // this look changed it
	}
	if err := s.setIndexTime(start); err != nil {
		return err
	}
	s.doubted = time.Time{}
	return nil
}

func (s *store) setIndexTime(t time.Time) error {
	index := filepath.Join(s.path, "index")
	if err := os.Chtimes(index, t, t); err != nil {
		return err
	}
	fi, err := os.Stat(index) // as the disk rounds it
	if err != nil {
		return err
	}
	s.indexTime = fi.ModTime()
	return nil
}

func durableEnv(on bool) []string {
	if !on {
		return nil
	}
	return []string{"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=core.fsync", "GIT_CONFIG_VALUE_0=objects,index",
		"GIT_CONFIG_KEY_1=core.fsyncMethod", "GIT_CONFIG_VALUE_1=batch"}
}

// seed fills a new index from the project's HEAD, so files it already has
// need not be stored again. Submodules are left out.
func (s *store) seed(ctx context.Context, p *project) error {
	tmp := filepath.Join(s.path, "index.seed")
	_ = os.Remove(tmp)
	env := []string{"GIT_INDEX_FILE=" + tmp}
	s.mu.Lock()
	borrowing := s.alternes != ""
	s.mu.Unlock()
	if _, _, err := s.call(ctx, p.Root, true, nil, env, "read-tree", "--empty"); err != nil {
		return err
	}
	if p.head != "" && borrowing {
		// Not with read-tree: the index would also name the trees of HEAD,
		// which only the project has, and write-tree of newer git (seen with
		// 2.53) takes them for written.
		out, _, err := s.call(ctx, p.Root, true, nil, nil, "ls-tree", "-r", "-z", "--full-tree", p.head)
		if err != nil {
			return err
		}
		entries := splitZ(out)
		entries = slices.DeleteFunc(entries, func(e string) bool { return strings.HasPrefix(e, "160000 ") }) // submodules
		if len(entries) > 0 {
			if _, _, err := s.call(ctx, p.Root, false, entries, env, "update-index", "-z", "--index-info"); err != nil {
				return err
			}
		}
		// The new index has no file times yet: compare every file once.
		// Unless there are too many, which take finds next.
		if n, err := indexEntries(tmp); err != nil {
			return err
		} else if n > 0 && n <= s.m.limits.Files {
			if err := s.refresh(ctx, p, env); err != nil {
				return err
			}
		}
		s.saveBorrowed(lookBorrowed(p.objects, borrowed{}))
	}
	return disk.Rename(tmp, filepath.Join(s.path, "index"))
}

// refresh compares the files whose times differ from the index with it, and
// brings the times of the equal ones up to date.
func (s *store) refresh(ctx context.Context, p *project, env []string) error {
	// Exit 1 only says that some files differ.
	if _, _, err := s.call(ctx, p.Root, false, nil, env, "update-index", "-q", "--refresh"); err != nil && exitCode(err) != 1 {
		return err
	}
	return nil
}

// indexEntries reads the entry count from an index's header.
func indexEntries(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var h [12]byte
	if _, err := f.Read(h[:]); err != nil || string(h[:4]) != "DIRC" {
		return 0, errors.New("the snapshot index is damaged")
	}
	return int(binary.BigEndian.Uint32(h[8:])), nil
}

// newestEntry is the latest time of a file in an index, leaving out those
// after now: git always compares them.
func newestEntry(path, format string, now time.Time) (newest time.Time, err error) {
	damaged := errors.New("the snapshot index is damaged")
	b, err := disk.ReadFile(path)
	if err != nil {
		return newest, err
	}
	// Version 4 has shortened names; git writes it only when told to.
	if len(b) < 12 || string(b[:4]) != "DIRC" || binary.BigEndian.Uint32(b[4:]) > 3 {
		return newest, damaged
	}
	flags := 40 + 20 // after the file's times, owner and size, and its hash
	if format == "sha256" {
		flags = 40 + 32
	}
	n := binary.BigEndian.Uint32(b[8:])
	for b = b[12:]; n > 0; n-- {
		if len(b) < flags+4 {
			return newest, damaged
		}
		t := time.Unix(int64(binary.BigEndian.Uint32(b[8:])), int64(binary.BigEndian.Uint32(b[12:])))
		if t.After(newest) && !t.After(now) {
			newest = t
		}
		name := flags + 2
		if b[flags]&0x40 != 0 {
			name += 2 // more flags
		}
		end := bytes.IndexByte(b[name:], 0)
		size := (name + end + 8) &^ 7 // one to eight zeros up to a multiple of eight
		if end < 0 || size > len(b) {
			return newest, damaged
		}
		b = b[size:]
	}
	return newest, nil
}

func (s *store) borrowedPath() string { return filepath.Join(s.path, "borrowed") }

// borrowed describes the project's object store: its packs, and for each
// folder of loose objects its time and how many it holds.
type borrowed struct {
	Objects string              `json:"objects"`
	Packs   []string            `json:"packs"`
	Loose   map[string][2]int64 `json:"loose"` // name: mtime, entries
}

// lookBorrowed looks at the project's object store, reading only folders
// that changed since old.
func lookBorrowed(objects string, old borrowed) borrowed {
	now := borrowed{Objects: objects, Loose: map[string][2]int64{}}
	if objects == "" {
		return now
	}
	packs, _ := os.ReadDir(filepath.Join(objects, "pack"))
	for _, e := range packs {
		if strings.HasSuffix(e.Name(), ".pack") {
			now.Packs = append(now.Packs, e.Name())
		}
	}
	entries, _ := os.ReadDir(objects)
	for _, e := range entries {
		if len(e.Name()) != 2 {
			continue
		}
		// Not e.Info(): Windows lists folders with times that lag behind.
		fi, err := os.Stat(filepath.Join(objects, e.Name()))
		if err != nil {
			continue
		}
		mtime := fi.ModTime().UnixNano()
		if was, ok := old.Loose[e.Name()]; ok && was[0] == mtime {
			now.Loose[e.Name()] = was
			continue
		}
		files, _ := os.ReadDir(filepath.Join(objects, e.Name()))
		now.Loose[e.Name()] = [2]int64{mtime, int64(len(files))}
	}
	return now
}

// lost reports whether objects may have gone from the project since old.
// Commits only add some, so they do not count.
func (now borrowed) lost(old borrowed) bool {
	if now.Objects != old.Objects {
		return true
	}
	for _, p := range old.Packs {
		if !slices.Contains(now.Packs, p) {
			return true
		}
	}
	for name, was := range old.Loose {
		if now.Loose[name][1] < was[1] {
			return true
		}
	}
	return false
}

func (s *store) saveBorrowed(b borrowed) {
	if data, err := json.Marshal(b); err == nil {
		_ = os.WriteFile(s.borrowedPath(), data, 0o600)
	}
}

// dropMissing removes index entries whose borrowed blob is gone (the
// project was garbage-collected), and returns them so their files are
// stored again. It looks only after the project's object store lost some.
func (s *store) dropMissing(ctx context.Context, p *project) ([]string, error) {
	var old borrowed
	b, err := disk.ReadFile(s.borrowedPath())
	known := err == nil && json.Unmarshal(b, &old) == nil
	now := lookBorrowed(p.objects, old)
	if known && !now.lost(old) {
		s.saveBorrowed(now)
		return nil, nil
	}
	out, _, err := s.call(ctx, p.Root, true, nil, nil, "ls-files", "-s", "-z")
	if err != nil {
		return nil, err
	}
	byOID := map[string][]string{}
	for _, e := range splitZ(out) {
		meta, name, ok := strings.Cut(e, "\t")
		f := strings.Fields(meta)
		if ok && len(f) == 3 {
			byOID[f[1]] = append(byOID[f[1]], name)
		}
	}
	oids := make([]string, 0, len(byOID))
	for o := range byOID {
		oids = append(oids, o)
	}
	missing, err := s.missing(ctx, oids)
	if err != nil {
		return nil, err
	}
	var paths []string
	for o := range missing {
		paths = append(paths, byOID[o]...)
	}
	sort.Strings(paths)
	if len(paths) > 0 {
		if _, _, err := s.call(ctx, p.Root, false, paths, nil, "update-index", "-z", "--force-remove", "--stdin"); err != nil {
			return nil, err
		}
	}
	s.saveBorrowed(now)
	return paths, nil
}

// missing reports which objects neither the store nor the project has.
func (s *store) missing(ctx context.Context, oids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(oids) == 0 {
		return out, nil
	}
	c := gitCall{dir: s.path, args: []string{"--git-dir=" + s.path, "cat-file", "--batch-check=%(objectname) %(objecttype)"},
		stdin: strings.NewReader(strings.Join(oids, "\n") + "\n")}
	s.mu.Lock()
	if s.alternes != "" {
		c.env = []string{"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + quoteAlternate(s.alternes)}
	}
	s.mu.Unlock()
	res, _, err := s.m.run(ctx, c)
	if err != nil {
		return nil, err
	}
	for _, l := range strings.Split(res, "\n") {
		if oid, ok := strings.CutSuffix(l, " missing"); ok {
			out[oid] = true
		}
	}
	return out, nil
}

var (
	noDirRE  = lazyregexp.New(`could not open directory '(.*?)/?': `)
	noStatRE = lazyregexp.New(`(?m)^(?:error: |warning: )?(.*?): Permission denied$`)
)

// update brings the index up to date with the files on disk.
func (s *store) update(ctx context.Context, p *project, stale []string, durable bool, tooMany error) (*state, error) {
	st := &state{}
	specs := p.pathspecs()
	// Both walk the whole project and only read: side by side.
	var others, warn2 string
	var othersErr error
	walked := make(chan struct{})
	go func() {
		defer close(walked)
		others, warn2, othersErr = s.call(ctx, p.Root, false, nil, nil,
			append([]string{"-c", s.excludesArg(), "ls-files", "-z", "-o", "--exclude-standard", "--"}, specs...)...)
	}()
	changed, warn1, err := s.changed(ctx, p, specs)
	<-walked
	if err != nil {
		return nil, err
	}
	if othersErr != nil {
		return nil, othersErr
	}
	// What git could not look into may hold anything: say so, or files that
	// become readable later would seem new.
	for _, m := range noDirRE.FindAllStringSubmatch(warn2, -1) {
		st.Skipped = append(st.Skipped, Skipped{Path: m[1] + "/", Reason: ReasonUnreadable})
	}
	for _, m := range noStatRE.FindAllStringSubmatch(warn1, -1) {
		st.Skipped = append(st.Skipped, Skipped{Path: m[1], Reason: ReasonUnreadable})
	}
	otherPaths := splitZ(others)
	indexed, err := indexEntries(filepath.Join(s.path, "index"))
	if err != nil {
		return nil, err
	}
	lim := s.m.limits
	if indexed+len(otherPaths) > lim.Files {
		return nil, tooMany
	}
	add, remove, err := s.sort(p, st, append(append(stale, changed...), otherPaths...))
	if err != nil {
		return nil, err
	}
	if len(remove) > 0 {
		if _, _, err := s.call(ctx, p.Root, false, remove, nil, "update-index", "-z", "--force-remove", "--stdin"); err != nil {
			return nil, err
		}
	}
	if len(add) > 0 {
		if _, _, err := s.call(ctx, p.Root, false, add, durableEnv(durable), "update-index", "-z", "--add", "--remove", "--replace", "--stdin"); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// refreshOver and refreshBytes are how many files, and how much, may look
// changed before git is asked to compare them with the index first. Less is
// simply stored.
const (
	refreshOver  = 200
	refreshBytes = 1 << 20
)

// fileStamp tells one state of a file from another without reading it.
type fileStamp struct {
	size  int64
	mtime time.Time
}

// changed lists the files that differ from the index. git goes by the times
// in the index, so an unchanged project is walked once and no file is read.
// Only when much looks changed (a checkout touches everything), or a large
// file does, are contents compared.
func (s *store) changed(ctx context.Context, p *project, specs []string) ([]string, string, error) {
	large := map[string]fileStamp{}
	look := func() (names []string, warn string, doubt bool, err error) {
		clear(large)
		out, warn, err := s.call(ctx, p.Root, false, nil, nil, append([]string{"diff-files", "-z", "--name-only", "--"}, specs...)...)
		if err != nil {
			return nil, "", false, err
		}
		names = splitZ(out)
		if len(names) > refreshOver {
			doubt = true
		}
		var total int64
		for _, n := range names {
			fi, err := os.Lstat(filepath.Join(p.Root, filepath.FromSlash(n)))
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}
			if fi.Size() <= s.m.limits.FileBytes {
				if total += fi.Size(); total > refreshBytes {
					doubt = true
				}
				continue
			}
			now := fileStamp{fi.Size(), fi.ModTime()}
			large[n] = now
			if was, ok := s.large[n]; !ok || was.size != now.size || !was.mtime.Equal(now.mtime) {
				doubt = true
			}
		}
		return names, warn, doubt, nil
	}
	names, warn, doubt, err := look()
	if err == nil && doubt {
		if err := s.refresh(ctx, p, nil); err != nil {
			return nil, "", err
		}
		names, warn, _, err = look()
	}
	if err != nil {
		return nil, "", err
	}
	s.large = large
	return names, warn, nil
}

// pathspecs limit a snapshot to the project folder, plus the .gitignore
// files above it: what they ignore decides what the folder's snapshot sees.
func (p *project) pathspecs() []string {
	if p.Prefix == "" {
		return nil
	}
	specs := []string{p.Prefix, ".gitignore"}
	for d := path.Dir(p.Prefix); d != "."; d = path.Dir(d) {
		specs = append(specs, d+"/.gitignore")
	}
	return specs
}

// contains reports whether a path from the store lies in the project folder.
func (p *project) contains(name string) bool {
	return p.Prefix == "" || strings.HasPrefix(name, p.Prefix+"/")
}

// sort splits changed paths into those to store and those that are gone,
// and records the ones a snapshot leaves out.
func (s *store) sort(p *project, st *state, paths []string) (add, remove []string, err error) {
	lim := s.m.limits
	var total int64
	seen := map[string]bool{}
	nested := map[string]bool{}
	dirs := map[string]dirKind{}
	for _, name := range paths {
		if seen[name] {
			continue
		}
		seen[name] = true
		if dir, ok := strings.CutSuffix(name, "/"); ok {
			nested[dir] = true
			continue
		}
		kind, at := classify(p.Root, path.Dir(name), dirs)
		if kind == dirNested {
			nested[at] = true
			continue
		}
		if kind == dirGone {
			remove = append(remove, name)
			continue
		}
		full := filepath.Join(p.Root, filepath.FromSlash(name))
		fi, lerr := os.Lstat(full)
		switch {
		case errors.Is(lerr, fs.ErrNotExist):
			remove = append(remove, name)
			continue
		case lerr != nil:
			st.Skipped = append(st.Skipped, Skipped{Path: name, Reason: ReasonUnreadable})
			continue
		case fi.IsDir():
			remove = append(remove, name)
			continue
		case fi.Mode()&fs.ModeSymlink != 0:
		case !fi.Mode().IsRegular():
			st.Skipped = append(st.Skipped, Skipped{Path: name, Reason: ReasonNotRegular})
			continue
		case fi.Size() > lim.FileBytes:
			st.Skipped = append(st.Skipped, Skipped{Path: name, Reason: ReasonTooLarge})
			continue
		default:
			f, oerr := os.Open(full)
			if oerr != nil {
				st.Skipped = append(st.Skipped, Skipped{Path: name, Reason: ReasonUnreadable})
				continue
			}
			_ = f.Close()
		}
		total += fi.Size()
		add = append(add, name)
		if len(add) > lim.NewFiles {
			return nil, nil, errs.Errorf("more than %d new or changed files", lim.NewFiles)
		}
		if total > lim.NewBytes {
			return nil, nil, errs.Errorf("more than %d MB of new or changed files", lim.NewBytes>>20)
		}
	}
	for d := range nested {
		st.Nested = append(st.Nested, d)
	}
	sort.Strings(st.Nested)
	return add, remove, nil
}

type dirKind int

const (
	dirPlain  dirKind = iota
	dirNested         // it, or a folder above it, is a repository of its own
	dirGone           // it, or a folder above it, is missing or not a folder
)

// classify says what the folder dir of root is, walking down from the top.
func classify(root, dir string, memo map[string]dirKind) (dirKind, string) {
	if dir == "." || dir == "" {
		return dirPlain, ""
	}
	if k, at := classify(root, path.Dir(dir), memo); k != dirPlain {
		return k, at
	}
	if k, ok := memo[dir]; ok {
		return k, dir
	}
	full := filepath.Join(root, filepath.FromSlash(dir))
	k := dirPlain
	if fi, err := os.Lstat(full); err == nil && !fi.IsDir() || errors.Is(err, fs.ErrNotExist) {
		k = dirGone
	} else if _, err := os.Lstat(filepath.Join(full, ".git")); err == nil {
		k = dirNested
	}
	memo[dir] = k
	return k, dir
}

// entry is one side of a difference; the zero value is an absent file.
type entry struct{ Mode, OID string }

func (e entry) absent() bool { return e.Mode == "" }

type change struct{ Old, New entry }

// diff lists the paths of the project folder that differ between two trees.
func (s *store) diff(ctx context.Context, p *project, a, b string) (map[string]change, error) {
	out := map[string]change{}
	if a == b {
		return out, nil
	}
	args := []string{"diff-tree", "-r", "-z", "--raw", "--no-renames", "--no-abbrev", a, b}
	if p.Prefix != "" {
		args = append(args, "--", p.Prefix)
	}
	res, _, err := s.call(ctx, "", true, nil, nil, args...)
	if err != nil {
		return nil, err
	}
	f := splitZ(res)
	for i := 0; i+1 < len(f); i += 2 {
		h := strings.Fields(strings.TrimPrefix(f[i], ":"))
		if len(h) < 5 {
			return nil, errors.New("git diff-tree: unexpected output")
		}
		mk := func(mode, oid string) entry {
			if mode == "000000" {
				return entry{}
			}
			return entry{mode, oid}
		}
		out[f[i+1]] = change{Old: mk(h[0], h[2]), New: mk(h[1], h[3])}
	}
	return out, nil
}

// lineCounts sums the inserted and deleted lines between two trees.
func (s *store) lineCounts(ctx context.Context, p *project, a, b string) (ins, del int) {
	args := []string{"diff-tree", "-r", "-z", "--numstat", "--no-renames", "--no-ext-diff", "--no-textconv", a, b}
	if p.Prefix != "" {
		args = append(args, "--", p.Prefix)
	}
	out, _, err := s.call(ctx, "", true, nil, nil, args...)
	if err != nil {
		return 0, 0
	}
	for _, l := range splitZ(out) {
		f := strings.SplitN(l, "\t", 3)
		if len(f) == 3 {
			i, _ := strconv.Atoi(f[0]) // "-" for a binary file
			d, _ := strconv.Atoi(f[1])
			ins, del = ins+i, del+d
		}
	}
	return ins, del
}

const refRoot = "refs/onlybash/"

var refPartRE = lazyregexp.New(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

func refName(session, id, what string) (string, error) {
	if !refPartRE.MatchString(session) || !refPartRE.MatchString(id) {
		return "", errs.Errorf("session %q or turn %q cannot name a snapshot", session, id)
	}
	return refRoot + session + "/" + id + "/" + what, nil
}

// refs names what is kept of a snapshot that is a turn's before or after.
func (st *state) refs(what string) map[string]string {
	refs := map[string]string{what: st.Tree}
	if st.Excludes != "" && what == "before" {
		refs["excludes"] = st.Excludes
	}
	return refs
}

// keep points refs at a snapshot's objects so gc leaves them alone.
func (s *store) keep(ctx context.Context, session, id, what string, st *state) error {
	var set calls.Builder
	for name, oid := range st.refs(what) {
		ref, err := refName(session, id, name)
		if err != nil {
			return err
		}
		set.WriteString("update " + ref + " " + oid + "\n")
	}
	return s.updateRefs(ctx, set.String())
}

// updateRefs runs commands of update-ref --stdin: one process for all refs.
func (s *store) updateRefs(ctx context.Context, commands string) error {
	_, _, err := s.m.run(ctx, gitCall{dir: s.path, args: []string{"--git-dir=" + s.path, "update-ref", "--stdin"}, stdin: strings.NewReader(commands)})
	var ge *gitError
	if errors.As(err, &ge) && strings.Contains(ge.stderr, "nonexistent object") {
		// The index names trees that the store lacks, as one seeded by an
		// earlier version can. The next snapshot begins a new one.
		_ = os.Remove(filepath.Join(s.path, "index"))
	}
	return err
}

// drop removes the refs below refs/onlybash/<sub>. The caller holds the
// lock. It reports how many refs the store still has.
func (s *store) drop(ctx context.Context, sub string) (left int, err error) {
	out, _, err := s.call(ctx, "", false, nil, nil, "for-each-ref", "--format=%(refname)", refRoot)
	if err != nil {
		return 0, err
	}
	var del calls.Builder
	for _, ref := range strings.Fields(out) {
		if strings.HasPrefix(ref, refRoot+sub+"/") {
			del.WriteString("delete " + ref + "\n")
		} else {
			left++
		}
	}
	if del.Len() == 0 {
		return left, nil
	}
	return left, s.updateRefs(ctx, del.String())
}
