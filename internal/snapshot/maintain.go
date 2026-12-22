package snapshot

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// garbagePath marks a store that dropped snapshots: their objects go with
// the next gc.
func (s *store) garbagePath() string { return filepath.Join(s.path, "garbage") }

// pruneAge keeps gc away from objects a snapshot may just be writing.
const pruneAge = time.Hour

// looseLimit is how many loose objects make a gc worth its time.
const looseLimit = 5000

// Maintain tidies the stores: snapshots of sessions that no longer exist
// are dropped, stores past the size limit lose their oldest turns, and git
// gc packs the rest. It stops at once when idle turns false, and gives way
// to any snapshot.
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
		m.gc(ctx, s)
		size, _ = usage(s.path)
	}
	for size > m.limits.StoreSize && len(live) > 0 && quiet() {
		n := (len(live) + 1) / 2
		for _, g := range live[:n] {
			m.forgetTurn(ctx, s, g)
		}
		live = live[n:]
		if !s.exists() {
			return
		}
		if !m.gc(ctx, s) {
			return
		}
		size, _ = usage(s.path)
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
		r.Error = "it was dropped to keep the snapshots under their size limit"
	}); err != nil {
		m.log.Warn("drop snapshots", "session_id", g.session, "err", err)
		return
	}
	m.dropRefs(ctx, s.key, g.session+"/"+g.id)
}

// gc packs a store. A snapshot that wants the store stops it.
func (m *Manager) gc(ctx context.Context, s *store) bool {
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
	if s.alternes == "" {
		var meta storeMeta
		if b, err := os.ReadFile(filepath.Join(s.path, "onlybash.json")); err == nil && json.Unmarshal(b, &meta) == nil {
			s.alternes = meta.Objects
		}
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.stopGC = nil
		s.mu.Unlock()
	}()
	if _, _, err := s.call(gctx, "", true, nil, nil, "gc", "--quiet", "--prune=1.hour.ago"); err != nil {
		if gctx.Err() == nil {
			// Borrowed objects the project pruned make git refuse; the
			// store works on, unpacked.
			m.log.Warn("snapshot gc", "store", s.key, "err", err)
		}
		return false
	}
	_ = os.Remove(s.garbagePath())
	return true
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
