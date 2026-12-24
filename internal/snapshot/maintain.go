package snapshot

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// garbagePath marks a store that dropped snapshots: their objects go with
// the next gc.
//
//go:noinline
func (s *store) garbagePath() string { return filepath.Join(s.path, "garbage") }

// pruneAge keeps gc away from objects a snapshot may just be writing.
const pruneAge = time.Hour

// looseLimit is how many loose objects make a gc worth its time.
const looseLimit = 5000

// Maintain tidies the stores: snapshots of sessions that no longer exist
// are dropped, a store past its size limit loses its oldest turns, all
// stores together theirs, and what is left is packed. It stops at once when
// idle turns false, and gives way to any snapshot.
func (m *Manager) Maintain(ctx context.Context, idle func() bool) {
	if m.noGit != nil {
		return
	}
	quiet := func() bool {
		m.mu.Lock()
		n := len(m.active) + len(m.restoring)
		m.mu.Unlock()
		return ctx.Err() == nil && n == 0 && idle()
	}
	for _, key := range m.storeKeys() {
		if !quiet() {
			return
		}
		m.maintainStore(ctx, m.store(key), quiet)
	}
	m.boundTotal(ctx, quiet)
}

// boundTotal drops the oldest turns of all projects until the stores
// together are within their limit.
func (m *Manager) boundTotal(ctx context.Context, quiet func() bool) {
	sizes, total := map[string]int64{}, int64(0)
	for _, key := range m.storeKeys() {
		sizes[key], _ = usage(m.store(key).path)
		total += sizes[key]
	}
	for total > m.limits.TotalSize && quiet() {
		var oldest *store
		var turns []group
		for key := range sizes {
			gs, err := m.groups(ctx, m.store(key))
			if err == nil && len(gs) > 0 && (oldest == nil || gs[0].at.Before(turns[0].at)) {
				oldest, turns = m.store(key), gs
			}
		}
		if oldest == nil {
			return
		}
		if _, ok := m.dropOldest(ctx, oldest, turns); !ok {
			return
		}
		now, _ := usage(oldest.path)
		total += now - sizes[oldest.key]
		sizes[oldest.key] = now
	}
}

// dropOldest drops the oldest eighth of a store's turns and frees their
// space. It returns the turns left; not ok means something else came first.
func (m *Manager) dropOldest(ctx context.Context, s *store, turns []group) (left []group, ok bool) {
	n := (len(turns) + 7) / 8
	for _, g := range turns[:n] {
		m.forgetTurn(ctx, s, g)
	}
	return turns[n:], !s.exists() || m.gc(ctx, s, "now")
}

func (m *Manager) maintainStore(ctx context.Context, s *store, quiet func() bool) {
	groups, err := m.groups(ctx, s)
	if err != nil {
		m.log.Warn("snapshot maintenance", "store", s.key, "err", err)
		return
	}
	live := groups[:0]
	for _, g := range groups {
		if _, err := os.Stat(filepath.Join(m.dir, "sessions", g.session)); os.IsNotExist(err) {
			m.dropRefs(ctx, s.key, g.session+"/"+g.id)
			continue
		}
		live = append(live, g)
	}
	if len(live) == 0 {
		m.dropRefs(ctx, s.key, "none") // removes a store without refs
		return
	}
	size, loose := usage(s.path)
	garbage := false
	if fi, err := os.Stat(s.garbagePath()); err == nil {
		garbage = time.Since(fi.ModTime()) > pruneAge
	}
	if garbage || loose > looseLimit || size > m.limits.StoreSize {
		m.gc(ctx, s, "1.hour.ago")
		size, _ = usage(s.path)
	}
	for ok := true; size > m.limits.StoreSize && len(live) > 1 && quiet(); size, _ = usage(s.path) {
		if live, ok = m.dropOldest(ctx, s, live); !ok {
			return
		}
	}
}

// group is the snapshots of one turn.
type group struct {
	session, id string
	at          time.Time
}

// groups lists the turns a store has snapshots of, oldest first. Turns
// without a record come first.
func (m *Manager) groups(ctx context.Context, s *store) ([]group, error) {
	if err := s.lock(ctx); err != nil {
		return nil, err
	}
	out, _, err := s.call(ctx, "", false, nil, nil, "for-each-ref", "--format=%(refname)", refRoot)
	s.unlock()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	times := map[string]map[string]time.Time{}
	var gs []group
	for _, ref := range strings.Fields(out) {
		parts := strings.Split(strings.TrimPrefix(ref, refRoot), "/")
		if len(parts) != 3 || seen[parts[0]+"/"+parts[1]] {
			continue
		}
		seen[parts[0]+"/"+parts[1]] = true
		if times[parts[0]] == nil {
			times[parts[0]] = map[string]time.Time{}
			recs, _, err := m.Records(parts[0])
			if err == nil {
				for _, r := range recs {
					times[parts[0]][r.ID] = r.At
				}
			}
		}
		gs = append(gs, group{parts[0], parts[1], times[parts[0]][parts[1]]})
	}
	sort.SliceStable(gs, func(i, j int) bool { return gs[i].at.Before(gs[j].at) })
	return gs, nil
}

// forgetTurn drops one turn's snapshots and says so in its record.
func (m *Manager) forgetTurn(ctx context.Context, s *store, g group) {
	if err := m.updateRecord(g.session, g.id, func(r *Record) {
		r.Before, r.After, r.Excludes = "", "", ""
		r.Gone, r.Error = true, "it was removed to keep the snapshots under their size limit"
	}); err != nil {
		m.log.Warn("drop snapshots", "session_id", g.session, "err", err)
		return
	}
	m.dropRefs(ctx, s.key, g.session+"/"+g.id)
}

// gc packs what a store's snapshots and its index use into one pack and
// removes the rest: packed objects at once, loose ones older than expire. A
// snapshot that wants the store stops it.
//
// It does what git gc does, except that a borrowed file the project has
// pruned since is passed over. git gc refuses to run from then on, and the
// store would grow without end.
func (m *Manager) gc(ctx context.Context, s *store, expire string) bool {
	if err := s.lock(ctx); err != nil {
		return false
	}
	defer s.unlock()
	if !s.exists() {
		return false
	}
	gctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	s.mu.Lock()
	s.stopGC = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.stopGC = nil
		s.mu.Unlock()
	}()
	if err := s.repack(gctx, expire); err != nil {
		if gctx.Err() == nil {
			m.log.Warn("snapshot gc", "store", s.key, "err", err)
		}
		return false
	}
	_ = os.Remove(s.garbagePath())
	return true
}

func (s *store) repack(ctx context.Context, expire string) error {
	if _, _, err := s.call(ctx, "", false, nil, nil, "pack-refs", "--all"); err != nil {
		return err
	}
	dir := filepath.Join(s.path, "objects", "pack")
	out, _, err := s.call(ctx, "", false, nil, nil, "pack-objects", "-q", "--all", "--indexed-objects",
		"--missing=allow-any", "--non-empty", filepath.Join(dir, "pack"))
	if err != nil {
		return err
	}
	name := strings.TrimSpace(out)
	if !treeRE.MatchString(name) {
		return nil // nothing to pack
	}
	// The new pack holds every object in use, so the older ones can go.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if n := e.Name(); strings.HasPrefix(n, "pack-") && !strings.HasPrefix(n, "pack-"+name+".") {
			if err := os.Remove(filepath.Join(dir, n)); err != nil {
				return err
			}
		}
	}
	if _, _, err := s.call(ctx, "", false, nil, nil, "prune-packed", "-q"); err != nil {
		return err
	}
	_, _, err = s.call(ctx, "", false, nil, nil, "prune", "--expire="+expire)
	return err
}

// usage is a store's size on disk and its number of loose objects.
func usage(dir string) (size int64, loose int) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			size += fi.Size()
		}
		if parent := filepath.Base(filepath.Dir(p)); len(parent) == 2 {
			loose++
		}
		return nil
	})
	return size, loose
}
