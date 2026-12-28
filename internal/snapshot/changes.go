package snapshot

// What one command changed in a project (card #483): the difference of a
// snapshot before it and one after it. They get no refs: gc removes them.

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	changedPaths = 200              // named
	changedFiles = 5                // with their lines
	lookPause    = 10 * time.Minute // without looks after one that took longer
)

// Changes are the files that changed while a command ran.
type Changes struct {
	Paths, Created, Deleted []string // full paths, sorted
	Files                   []FileChange
	More                    int  // changed files that are not in Files
	Shared                  bool // another command ran in the project meanwhile
	Skipped                 bool // not looked at: a git command moved the working tree
	Unavailable             bool // the changes, or some of them, are not known
}

// FileChange is one changed file with its lines.
type FileChange struct {
	Path             string // full
	Name             string // from the project folder, with slashes
	Created, Deleted bool
	Added, Removed   int
	Lines            []string // of a patch, from the first "@@" on; none for a binary file
}

// look is a command that is being looked at.
type look struct {
	key    string
	shared bool
}

// Watch records the files of the project in dir before a command, and returns
// what to call after it. That is nil where there are no snapshots.
func (m *Manager) Watch(ctx context.Context, dir string) func(context.Context) *Changes {
	if m.Unsupported(dir) != "" {
		return nil
	}
	unknown := func(context.Context) *Changes { return &Changes{Unavailable: true} }
	p, err := m.resolve(ctx, dir)
	if err != nil {
		return unknown
	}
	s := m.store(p.Key)
	before, err := m.lookAt(ctx, s, p, nil)
	if err != nil {
		return unknown
	}
	l := &look{key: p.Key}
	m.mu.Lock()
	for o := range m.looks {
		if o.key == l.key {
			o.shared, l.shared = true, true
		}
	}
	if m.looks == nil {
		m.looks = map[*look]struct{}{}
	}
	m.looks[l] = struct{}{}
	m.mu.Unlock()
	return func(ctx context.Context) *Changes {
		m.mu.Lock()
		delete(m.looks, l)
		shared := l.shared
		m.mu.Unlock()
		c := &Changes{Shared: shared}
		if _, err := m.lookAt(ctx, s, p, func(ctx context.Context, s *store, st *state) error {
			return s.changes(ctx, p, before.Tree, st.Tree, c)
		}); err != nil {
			return &Changes{Unavailable: true, Shared: shared}
		}
		return c
	}
}

// lookAt takes a snapshot for a command, which waits at most Limits.Look.
func (m *Manager) lookAt(ctx context.Context, s *store, p *project, use func(context.Context, *store, *state) error) (*state, error) {
	s.mu.Lock()
	paused := time.Now().Before(s.noLooks)
	s.mu.Unlock()
	if paused {
		return nil, errTooSlow
	}
	tctx, cancel := context.WithTimeout(ctx, m.limits.Look)
	defer cancel()
	st, err := m.snap(tctx, p, m.limits.Time, false, func(s *store, st *state) error {
		if use == nil {
			return nil
		}
		return use(tctx, s, st)
	})
	if tctx.Err() != nil && ctx.Err() == nil {
		s.mu.Lock()
		s.noLooks = time.Now().Add(lookPause)
		s.mu.Unlock()
	}
	return st, err
}

// changes fills c with what differs between two trees.
func (s *store) changes(ctx context.Context, p *project, a, b string, c *Changes) error {
	files, err := s.diff(ctx, p, a, b)
	if err != nil || len(files) == 0 {
		return err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	full := func(name string) string { return filepath.Join(p.Root, filepath.FromSlash(name)) }
	for _, name := range names[:min(len(names), changedPaths)] {
		c.Paths = append(c.Paths, full(name))
		if files[name].Old.absent() {
			c.Created = append(c.Created, full(name))
		} else if files[name].New.absent() {
			c.Deleted = append(c.Deleted, full(name))
		}
	}
	shown := names[:min(len(names), changedFiles)]
	c.More = len(names) - len(shown)
	for _, name := range shown {
		patch, cut, err := s.patch(ctx, "--no-renames", a, b, name)
		if err != nil {
			return err
		}
		f := FileChange{Path: full(name), Name: p.rel(name), Created: files[name].Old.absent(), Deleted: files[name].New.absent()}
		if i := strings.Index(patch, "\n@@ "); i >= 0 {
			f.Lines = strings.Split(strings.TrimSuffix(patch[i+1:], "\n"), "\n")
		}
		for _, l := range f.Lines {
			if strings.HasPrefix(l, "+") {
				f.Added++
			} else if strings.HasPrefix(l, "-") {
				f.Removed++
			}
		}
		c.Unavailable = c.Unavailable || cut
		c.Files = append(c.Files, f)
	}
	return nil
}
