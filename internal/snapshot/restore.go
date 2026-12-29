package snapshot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// What to do with conflicts.
const (
	OnConflictRefuse = "refuse"
	OnConflictSkip   = "skip"
	OnConflictForce  = "force"
)

// Conflict reasons. The first group can be forced: the safety snapshot
// holds what would be replaced. The second cannot.
const (
	ReasonEditedSince   = "edited_since"         // differs from what the last dropped turn left
	ReasonEditedBetween = "edited_between_turns" // changed between two dropped turns
	ReasonShared        = "shared_turn"          // another conversation ran in the project meanwhile
	ReasonUnfinished    = "unfinished_turn"      // the turn has no "after"

	ReasonMissingBlob   = "old_content_missing" // git no longer has the old content
	ReasonWasIgnored    = "ignored_before"      // ignored before the turn, so its old content is unknown
	ReasonNotCaptured   = "not_captured"        // something is there that no snapshot holds
	ReasonSymlinkParent = "symlinked_folder"    // a folder on the way is a symlink
)

// PathReason names a path and why it is listed.
type PathReason struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Conflict is a path a restore does not replace without being told to.
type Conflict struct {
	Path     string `json:"path"`
	Reason   string `json:"reason"`
	CanForce bool   `json:"can_force"`
}

// Request asks for the files of a session's project as they were before a
// turn, or (Undo) before the last restore.
type Request struct {
	Session    string
	TaskID     string
	Undo       bool
	DryRun     bool
	OnConflict string // "" is refuse
	// ExpectedTree is a dry run's Tree: the restore is refused when a file
	// it would touch changed since that dry run.
	ExpectedTree string
	// Then runs after the files were restored, while no turn can start.
	Then func(*Result) error
}

// Result is what a restore did, or for a dry run would do. Paths are
// relative to the project folder.
type Result struct {
	DryRun    bool         `json:"dry_run"`
	Restored  []string     `json:"restored"`
	Deleted   []string     `json:"deleted"`
	Skipped   []PathReason `json:"skipped"`
	Failed    []PathReason `json:"failed"`
	Conflicts []Conflict   `json:"conflicts"`
	// NotCovered are paths the turns' snapshots left out: whether they
	// changed is not known, and they are never touched.
	NotCovered []PathReason `json:"not_covered"`
	// Tree is the snapshot of the current files the answer rests on.
	Tree string `json:"tree,omitempty"`
}

var (
	// ErrSessionBusy: a turn of this conversation is running.
	ErrSessionBusy = errors.New("a turn is still running in this conversation; wait for it to finish")
	// ErrProjectBusy: something else is running in the project.
	ErrProjectBusy = errors.New("another conversation or agent is working in this project; wait for it to finish")
	// ErrChanged: files changed since the dry run.
	ErrChanged = errors.New("files changed since the preview; look at it again")
)

// ConflictError refuses a restore because of conflicts.
type ConflictError struct{ Result *Result }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%d file(s) changed since, or cannot be restored safely; nothing was written", len(e.Result.Conflicts))
}

// UnavailableError says why there is nothing to restore from.
type UnavailableError struct{ Reason string }

func (e *UnavailableError) Error() string { return e.Reason }

//go:noinline
func unavailable(format string, args ...any) error {
	return &UnavailableError{Reason: fmt.Sprintf(format, args...)}
}

// dropped returns the records to go back over, oldest first.
func (m *Manager) dropped(req Request) ([]*Record, error) {
	recs, undo, err := m.Records(req.Session)
	if err != nil {
		return nil, err
	}
	i := -1
	if req.Undo {
		i = slices.IndexFunc(recs, func(r *Record) bool { return undo != "" && r.ID == undo })
		if i < 0 {
			return nil, unavailable("there is no restore to undo")
		}
		recs = recs[i : i+1]
	} else {
		i = slices.IndexFunc(recs, func(r *Record) bool { return r.ofTask(req.TaskID) })
		if i < 0 {
			return nil, noRecord(len(recs) >= m.limits.Turns, len(recs))
		}
		recs = recs[i:]
	}
	return recs, usable(recs)
}

// usable says why records cannot be gone back over, or nil.
func usable(recs []*Record) error {
	first := recs[0]
	if first.Gone {
		return unavailable("the snapshot from before this prompt is gone: %s", first.Error)
	}
	if first.Before == "" {
		if first.Error != "" {
			return unavailable("no snapshot was taken before this prompt: %s", first.Error)
		}
		return unavailable("no snapshot was taken before this prompt")
	}
	for _, r := range recs[1:] {
		if r.Before != "" && (r.Store != first.Store || r.Project != first.Project) {
			return unavailable("the turns since this prompt ran in different folders")
		}
	}
	return nil
}

// Restore puts files back. Only paths the dropped turns changed are
// touched; see the package comment for the guarantees.
func (m *Manager) Restore(ctx context.Context, req Request) (*Result, error) {
	switch req.OnConflict {
	case "":
		req.OnConflict = OnConflictRefuse
	case OnConflictRefuse, OnConflictSkip, OnConflictForce:
	default:
		return nil, errs.Errorf("unknown on_conflict %q", req.OnConflict)
	}
	recs, err := m.dropped(req)
	if err != nil {
		return nil, err
	}
	first := recs[0]
	if why := m.Unsupported(first.Project); why != "" {
		return nil, unavailable("%s", why)
	}
	p, err := m.resolve(ctx, first.Project)
	if err != nil {
		return nil, err
	}
	if p.Key != first.Store || p.Dir != first.Project {
		return nil, unavailable("the project folder now belongs to another repository")
	}
	if !m.store(p.Key).exists() {
		return nil, unavailable("the snapshots of this project were removed")
	}
	release, err := m.claim(ctx, req.Session, p.Key)
	if err != nil {
		return nil, err
	}
	defer release()
	// From here on no turn starts in the project, so the records are final.
	if recs, err = m.dropped(req); err != nil {
		return nil, err
	}
	if recs[0].Store != p.Key || recs[0].Project != p.Dir {
		return nil, unavailable("the snapshots changed; try again")
	}
	if !req.DryRun {
		// A client that hangs up must not leave the files half restored.
		ctx = context.WithoutCancel(ctx)
	}
	res, err := m.restore(ctx, req, p, recs)
	if err != nil || req.DryRun || req.Then == nil {
		return res, err
	}
	return res, req.Then(res)
}

// claim keeps turns out of a project while its files are restored. A turn
// that was just stopped gets a moment to finish.
func (m *Manager) claim(ctx context.Context, session, key string) (func(), error) {
	deadline := time.NewTimer(dyingWait)
	defer deadline.Stop()
	for late := false; ; {
		m.mu.Lock()
		err, dying := m.busyLocked(session, key)
		if err == nil {
			m.restoring[key] = true
			m.mu.Unlock()
			return func() {
				m.mu.Lock()
				delete(m.restoring, key)
				m.broadcastLocked()
				m.mu.Unlock()
			}, nil
		}
		ch := m.changed
		m.mu.Unlock()
		if !dying || late {
			return nil, err
		}
		select {
		case <-ch:
		case <-deadline.C:
			late = true
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// busyLocked says what stands in the way of a restore, and whether all of
// it is on its way out.
func (m *Manager) busyLocked(session, key string) (err error, dying bool) {
	dying = true
	for t := range m.active {
		own := t.session == session && t.top
		if !own && t.key != key && t.key != "" {
			continue
		}
		if own {
			err = ErrSessionBusy
		} else if err == nil {
			err = ErrProjectBusy
		}
		dying = dying && (t.ctx.Err() != nil || t.over)
	}
	if m.restoring[key] && err == nil {
		return ErrProjectBusy, false
	}
	return err, dying
}

// step is one file to put back.
type step struct {
	_      [0]func()
	path   string // from the store's root
	target entry  // what it becomes; absent: deleted
	now    entry  // what the safety snapshot holds
	// conflict is "" when nothing stands in the way.
	conflict string
	canForce bool
}

var treeRE = lazyregexp.New(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

func (m *Manager) restore(ctx context.Context, req Request, p *project, recs []*Record) (*Result, error) {
	rec := &Record{ID: "rst_" + randomHex(8), Kind: KindRestore, At: time.Now().UTC(), Project: p.Dir, Root: p.Root, Store: p.Key}
	keep := func(s *store, st *state) error {
		if req.DryRun {
			return nil
		}
		return s.keep(ctx, req.Session, rec.ID, "before", st)
	}
	// 1. The safety snapshot. Without one nothing is written.
	st, err := m.snap(ctx, p, restoreTime, true, keep)
	if err != nil {
		return nil, errs.Errorf("the current files could not be saved first, so nothing was restored: %w", err)
	}
	recorded := false
	defer func() {
		if !req.DryRun && !recorded {
			m.dropRefs(ctx, p.Key, req.Session+"/"+rec.ID)
		}
	}()
	s := m.store(p.Key)
	if err := s.lock(ctx); err != nil {
		return nil, err
	}
	locked := true
	unlock := func() {
		if locked {
			s.unlock()
			locked = false
		}
	}
	defer unlock()

	// 2. The plan.
	steps, err := m.plan(ctx, s, p, recs, st)
	if err != nil {
		return nil, err
	}
	res := &Result{DryRun: req.DryRun, Tree: st.Tree, Restored: []string{}, Deleted: []string{},
		Skipped: []PathReason{}, Failed: []PathReason{}, Conflicts: []Conflict{}, NotCovered: []PathReason{}}
	for _, x := range notCovered(recs, st) {
		if p.contains(x.Path) || p.Prefix == strings.TrimSuffix(x.Path, "/") {
			res.NotCovered = append(res.NotCovered, PathReason{p.rel(x.Path), x.Reason})
		}
	}
	if req.ExpectedTree != "" && req.ExpectedTree != st.Tree {
		if !treeRE.MatchString(req.ExpectedTree) {
			return nil, ErrChanged
		}
		since, err := s.diff(ctx, p, req.ExpectedTree, st.Tree)
		if err != nil {
			return nil, ErrChanged
		}
		for _, x := range steps {
			if _, ok := since[x.path]; ok {
				return nil, ErrChanged
			}
		}
	}
	var todo []step
	for _, x := range steps {
		if x.conflict != "" {
			res.Conflicts = append(res.Conflicts, Conflict{Path: p.rel(x.path), Reason: x.conflict, CanForce: x.canForce})
			if req.OnConflict != OnConflictForce || !x.canForce {
				res.Skipped = append(res.Skipped, PathReason{p.rel(x.path), x.conflict})
				continue
			}
		}
		todo = append(todo, x)
	}
	if req.DryRun {
		for _, x := range todo {
			res.done(p, x)
		}
		return res, nil
	}
	if len(res.Conflicts) > 0 && req.OnConflict == OnConflictRefuse {
		res.Restored, res.Deleted = []string{}, []string{}
		return res, &ConflictError{Result: res}
	}
	if len(todo) == 0 {
		return res, nil
	}

	// 3. Record the restore before the first write, so a daemon that dies
	// half way leaves something to undo from.
	unlock()
	rec.Before, rec.Excludes, rec.Skipped, rec.Nested = st.Tree, st.Excludes, st.Skipped, st.Nested
	if err := m.append(ctx, req.Session, rec, true); err != nil {
		return nil, errs.Errorf("the restore could not be recorded, so nothing was restored: %w", err)
	}
	recorded = true
	if err := s.lock(ctx); err != nil {
		return nil, err
	}
	locked = true

	// 4. Write.
	done, err := m.write(ctx, s, p, recs[0].Before, todo, res)
	if err != nil {
		return nil, err
	}

	// 5. What the project looks like now is the safety tree with the steps
	// applied. It is computed, not read back: an edit a person makes at
	// this moment must not pass for the restore's own.
	after, err := s.apply(ctx, p, st.Tree, done)
	if err == nil {
		err = s.keep(ctx, req.Session, rec.ID, "after", &state{Tree: after})
	}
	var ins, del int
	if err == nil {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ins, del = s.lineCounts(cctx, p, st.Tree, after)
		cancel()
	} else {
		m.log.Warn("record restore", "session_id", req.Session, "err", err)
		after = ""
	}
	unlock()
	if err := m.updateRecord(req.Session, rec.ID, func(r *Record) {
		r.After, r.Files, r.Insertions, r.Deletions = after, len(done), ins, del
	}); err != nil {
		m.log.Warn("record restore", "session_id", req.Session, "err", err)
	}
	return res, nil
}

func (m *Manager) updateRecord(session, id string, change func(*Record)) error {
	l := m.sessionLock(session)
	l.Lock()
	defer l.Unlock()
	f, err := m.load(session)
	if err != nil {
		return err
	}
	i := f.find(id)
	if i < 0 {
		return nil
	}
	change(f.Records[i])
	return m.save(session, f)
}

func (r *Result) done(p *project, x step) {
	if x.target.absent() {
		r.Deleted = append(r.Deleted, p.rel(x.path))
	} else {
		r.Restored = append(r.Restored, p.rel(x.path))
	}
}

// rel turns a path from the store's root into one from the project folder.
//
//go:noinline
func (p *project) rel(name string) string {
	if p.Prefix == "" {
		return name
	}
	return strings.TrimPrefix(name, p.Prefix+"/")
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// notCovered collects what the snapshots involved left out.
func notCovered(recs []*Record, st *state) []Skipped {
	out := slices.Clone(st.Skipped)
	nested := slices.Clone(st.Nested)
	for _, r := range recs {
		out = mergeSkipped(out, r.Skipped)
		nested = mergeNames(nested, r.Nested)
	}
	for _, n := range nested {
		out = append(out, Skipped{Path: n + "/", Reason: ReasonNested})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// plan lists the files to put back and what stands in their way. The
// caller holds the store.
func (m *Manager) plan(ctx context.Context, s *store, p *project, recs []*Record, st *state) ([]step, error) {
	target := recs[0].Before
	want, err := s.diff(ctx, p, target, st.Tree)
	if err != nil {
		return nil, err
	}
	candidate := map[string]bool{}
	conflict := map[string]string{} // forceable ones
	note := func(name, reason string) {
		if conflict[name] == "" {
			conflict[name] = reason
		}
	}
	var last *Record // the previous record with a "before"
	for _, r := range recs {
		if r.Before == "" {
			continue // its changes show as changes between turns
		}
		if last != nil && last.After != "" {
			gap, err := s.diff(ctx, p, last.After, r.Before)
			if err != nil {
				return nil, err
			}
			for name := range gap {
				note(name, ReasonEditedBetween)
			}
		}
		end, why := r.After, ""
		if end == "" {
			end, why = st.Tree, ReasonUnfinished
		} else if len(r.SharedWith) > 0 {
			why = ReasonShared
		}
		files, err := s.diff(ctx, p, r.Before, end)
		if err != nil {
			return nil, err
		}
		for name := range files {
			candidate[name] = true
			if why != "" {
				note(name, why)
			}
		}
		for _, name := range r.Late {
			note(name, ReasonEditedSince)
		}
		last = r
	}
	if last.After != "" {
		since, err := s.diff(ctx, p, last.After, st.Tree)
		if err != nil {
			return nil, err
		}
		for name := range since {
			note(name, ReasonEditedSince)
		}
	}

	left := notCovered(recs, st)
	uncovered := func(name string) string {
		for _, x := range left {
			if x.Path == name || strings.HasSuffix(x.Path, "/") && strings.HasPrefix(name, x.Path) {
				return x.Reason
			}
		}
		return ""
	}
	var steps []step
	var oids, deletions []string
	for name := range candidate {
		if !p.contains(name) {
			continue
		}
		why := uncovered(name)
		c, differs := want[name]
		if !differs && why == "" {
			continue // already as it was
		}
		x := step{path: name, target: c.Old, now: c.New, conflict: conflict[name], canForce: true}
		if why != "" {
			x.conflict, x.canForce = why, false
		}
		steps = append(steps, x)
		if x.target.absent() {
			deletions = append(deletions, name)
		} else {
			oids = append(oids, x.target.OID)
		}
	}
	sort.Slice(steps, func(i, j int) bool { return steps[i].path < steps[j].path })

	missing, err := s.missing(ctx, oids)
	if err != nil {
		return nil, err
	}
	ignored, err := s.ignoredIn(ctx, target, recs[0].Excludes, deletions)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return nil, errs.Errorf("open project folder: %w", err)
	}
	defer root.Close()
	gone := map[string]bool{} // deleted first, so not in the way of the rest
	for _, x := range steps {
		if x.target.absent() && x.canForce {
			gone[p.rel(x.path)] = true
		}
	}
	for i := range steps {
		x := &steps[i]
		if x.conflict != "" && !x.canForce {
			continue
		}
		why := ""
		switch {
		case missing[x.target.OID] && !x.target.absent():
			why = ReasonMissingBlob
		case x.target.absent() && ignored[x.path]:
			why = ReasonWasIgnored
		default:
			why = blocked(root, p.rel(x.path), x.now, gone)
		}
		if why != "" {
			x.conflict, x.canForce = why, false
		}
	}
	return steps, nil
}

// ignoredIn reports which of names the ignore rules of a tree covered. A
// file that was ignored then, and is not any more, looks new without being
// so: a turn that edits .gitignore must not get a person's files deleted.
func (s *store) ignoredIn(ctx context.Context, tree, excludes string, names []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(names) == 0 {
		return out, nil
	}
	dir, err := os.MkdirTemp(s.path, "ignore-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	work, rules := filepath.Join(dir, "work"), filepath.Join(dir, "excludes")
	if err := os.Mkdir(work, 0o700); err != nil {
		return nil, err
	}
	blob := func(oid string) (string, error) {
		b, _, err := s.call(ctx, "", true, nil, nil, "cat-file", "blob", oid)
		return b, err
	}
	data := ""
	if excludes != "" {
		if data, err = blob(excludes); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(rules, []byte(data), 0o600); err != nil {
		return nil, err
	}
	list, _, err := s.call(ctx, "", true, nil, nil, "ls-tree", "-r", "-z", tree)
	if err != nil {
		return nil, err
	}
	for _, e := range splitZ(list) {
		meta, name, ok := strings.Cut(e, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || path.Base(name) != ".gitignore" || !strings.HasPrefix(f[0], "100") {
			continue
		}
		text, err := blob(f[2])
		if err != nil {
			// Its rules are unknown, so anything may have been ignored.
			for _, n := range names {
				out[n] = true
			}
			return out, nil
		}
		full := filepath.Join(work, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
			return nil, err
		}
	}
	// check-ignore refuses literal pathspecs; "./" keeps a leading ":" from
	// being read as pathspec magic.
	ask := make([]string, len(names))
	for i, n := range names {
		ask[i] = "./" + n
	}
	res, _, err := s.call(ctx, work, false, ask, []string{"GIT_LITERAL_PATHSPECS=0"}, "-c", "core.excludesFile="+rules, "check-ignore", "--no-index", "-z", "--stdin")
	if err != nil && exitCode(err) != 1 { // 1: none is ignored
		return nil, err
	}
	for _, n := range splitZ(res) {
		out[strings.TrimPrefix(n, "./")] = true
	}
	return out, nil
}

// apply computes the tree that results from doing steps to tree.
func (s *store) apply(ctx context.Context, p *project, tree string, steps []step) (string, error) {
	index := filepath.Join(s.path, "index.restore")
	defer os.Remove(index)
	_ = os.Remove(index)
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, _, err := s.call(ctx, p.Root, true, nil, env, "read-tree", tree); err != nil {
		return "", err
	}
	var gone, info []string
	for _, x := range steps {
		if x.target.absent() {
			gone = append(gone, x.path)
		} else {
			info = append(info, x.target.Mode+" "+x.target.OID+"\t"+x.path)
		}
	}
	if len(gone) > 0 {
		if _, _, err := s.call(ctx, p.Root, false, gone, env, "update-index", "-z", "--force-remove", "--stdin"); err != nil {
			return "", err
		}
	}
	if len(info) > 0 {
		if _, _, err := s.call(ctx, p.Root, false, info, env, "update-index", "-z", "--add", "--replace", "--index-info"); err != nil {
			return "", err
		}
	}
	out, _, err := s.call(ctx, p.Root, false, nil, env, "write-tree", "--missing-ok")
	return strings.TrimSpace(out), err
}
