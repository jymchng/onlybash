package snapshot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// Manager takes and restores the snapshots of one data directory.
type Manager struct {
	dir    string // the data directory
	git    string
	noGit  error
	limits Limits
	log    *slog.Logger
	onGit  func(args []string) // tests: every git command started
	swap   swapFunc            // disk.Swap; tests make it fail

	mu        sync.Mutex
	stores    map[string]*store
	active    map[*Turn]struct{}
	restoring map[string]bool        // store keys being restored
	joined    int                    // turns so far
	changed   chan struct{}          // closed when active or restoring shrinks
	sessions  map[string]*sync.Mutex // guards one session's records
	told      map[string]bool        // problems a person was told about
	looks     map[*look]struct{}     // commands that are being looked at

	bg     context.Context // of work outside a turn
	stopBG context.CancelFunc
	bgDone sync.WaitGroup
}

// New builds a manager over the data directory dir. Nothing is created and
// no process starts until the first snapshot.
func New(dir string, limits Limits, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	m := &Manager{
		dir: dir, limits: limits, log: log, swap: disk.Swap,
		stores: map[string]*store{}, active: map[*Turn]struct{}{}, restoring: map[string]bool{},
		changed: make(chan struct{}), sessions: map[string]*sync.Mutex{}, told: map[string]bool{},
	}
	m.bg, m.stopBG = context.WithCancel(context.Background())
	if m.git, m.noGit = exec.LookPath("git"); m.noGit != nil {
		m.noGit = errors.New("git is not installed")
	}
	return m
}

// Close stops the work outside turns and waits for it.
func (m *Manager) Close() {
	m.mu.Lock()
	m.stopBG()
	m.mu.Unlock()
	m.bgDone.Wait()
}

// Record kinds.
const (
	KindTurn    = "" // a turn of the conversation
	KindRestore = "restore"
)

// Record is what snapshots.json keeps about one turn, or one restore.
type Record struct {
	ID         string    `json:"task_id"`
	Kind       string    `json:"kind,omitempty"`
	Project    string    `json:"project,omitempty"`
	Root       string    `json:"root,omitempty"`
	Store      string    `json:"store,omitempty"`
	Before     string    `json:"before,omitempty"`
	After      string    `json:"after,omitempty"`
	Excludes   string    `json:"excludes,omitempty"`
	At         time.Time `json:"at"`
	Files      int       `json:"files"`
	Insertions int       `json:"insertions"`
	Deletions  int       `json:"deletions"`
	Skipped    []Skipped `json:"skipped,omitempty"`
	Nested     []string  `json:"nested,omitempty"`
	SharedWith []string  `json:"shared_with,omitempty"`
	// Late are paths that After holds as they were changed once the turn was
	// over, so not by it.
	Late []string `json:"late,omitempty"`
	// Error is why Before or After is missing.
	Error string `json:"error,omitempty"`
	// Gone: there was a snapshot, and Error says why it was removed.
	Gone bool `json:"gone,omitempty"`
}

type recordFile struct {
	Version int       `json:"version"`
	Records []*Record `json:"records"`
	// Undo is the restore /rewind undo takes back.
	Undo string `json:"undo,omitempty"`
}

//go:noinline
func (f *recordFile) find(id string) int {
	return slices.IndexFunc(f.Records, func(r *Record) bool { return r.ID == id })
}

//go:noinline
func (m *Manager) recordsPath(session string) string {
	return filepath.Join(m.dir, "sessions", session, "snapshots.json")
}

func (m *Manager) sessionLock(session string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.sessions[session]
	if l == nil {
		l = &sync.Mutex{}
		m.sessions[session] = l
	}
	return l
}

func (m *Manager) load(session string) (*recordFile, error) {
	f := &recordFile{Version: 1}
	b, err := disk.ReadFile(m.recordsPath(session))
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, errs.Errorf("read snapshot records: %w", err)
	}
	if err := json.Unmarshal(b, f); err != nil {
		// Damaged, as by a power cut: the turns it still names can be put back,
		// and those to come.
		path := m.recordsPath(session)
		if err := disk.Rename(path, path+".bak"); err != nil {
			return nil, errs.Errorf("put the damaged snapshot records aside: %w", err)
		}
		*f = recordFile{Version: 1, Records: disk.Salvage[*Record](b, "records")}
		if err := m.save(session, f); err != nil {
			return nil, err
		}
	}
	f.Records = slices.DeleteFunc(f.Records, func(r *Record) bool { return r == nil })
	return f, nil
}

func (m *Manager) save(session string, f *recordFile) error {
	b, err := json.MarshalIndent(f, "", " ")
	if err != nil {
		return err
	}
	if err := writeFile(m.recordsPath(session), append(b, '\n')); err != nil {
		return errs.Errorf("write snapshot records: %w", err)
	}
	return nil
}

// Unsupported says why no snapshots are taken of a folder, or "".
func (m *Manager) Unsupported(dir string) string {
	if m.noGit != nil {
		return m.noGit.Error()
	}
	if dir == "" {
		return "the conversation has no project folder"
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "the project folder cannot be read"
	}
	real = filepath.Clean(real)
	if filepath.Dir(real) == real {
		return "the project folder is the root of the filesystem"
	}
	if home, err := os.UserHomeDir(); err == nil {
		if h, err := filepath.EvalSymlinks(home); err == nil && filepath.Clean(h) == real {
			return "the project folder is your home folder"
		}
	}
	data := m.dir
	if d, err := filepath.EvalSymlinks(data); err == nil {
		data = d
	}
	if rel, err := filepath.Rel(real, data); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "the project folder contains OnlyBash's data directory"
	}
	return ""
}

// Turn is a run that may change a project's files.
type Turn struct {
	session string
	id      string
	dir     string
	top     bool // a person's turn, which gets snapshots
	ctx     context.Context
	project *project // nil when the folder could not be resolved
	key     string   // the project's store, "" until resolved

	shared            map[string]bool
	recorded          bool
	record            string // its record's id once that is kept; guarded by the manager's mu
	ended             bool
	nth               int       // in the order of Join
	over              bool      // it changes no more files; guarded by the manager's mu
	overAt            time.Time // since when, by fileClock
	inserted, deleted int       // lines, once it ended
	problem           error     // why a snapshot of this turn failed
}

func (m *Manager) broadcastLocked() {
	close(m.changed)
	m.changed = make(chan struct{})
}

// Problem says why this turn's files cannot be put back, once for each
// project and reason; otherwise it is "".
func (m *Manager) Problem(t *Turn) string {
	if t == nil || t.problem == nil {
		return ""
	}
	err := t.problem
	t.problem = nil
	// A project that is off was reported when it went off.
	if errors.Is(err, errOff) || errors.Is(err, context.Canceled) {
		return ""
	}
	kind := err.Error()
	var ge *gitError
	var pe *fs.PathError
	if errors.As(err, &ge) || errors.As(err, &pe) {
		kind = "" // a full disk names another file every time
		if why := m.unwritable(err); why != "" {
			err, kind = errors.New(why), why
		}
	}
	key := t.dir + "\x00" + kind
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.told[key] {
		return ""
	}
	m.told[key] = true
	return err.Error()
}

// unwritable says in plain words that the place of the snapshots cannot be written
// to, when that is so: git's own words name its lock files.
func (m *Manager) unwritable(err error) string {
	reason, _ := disk.Why(err)
	if reason != "" {
		return reason
	}
	if strings.Contains(err.Error(), "No space left on device") {
		return "the disk is full"
	}
	f, err := os.CreateTemp(filepath.Join(m.dir, "snapshots"), "room-*.tmp")
	if err == nil {
		_, err = f.Write(make([]byte, 8<<10))
		err = errors.Join(err, f.Close(), os.Remove(f.Name()))
	}
	reason, _ = disk.Why(err)
	return reason
}

// dyingWait bounds the wait for a stopped turn to let go of the files.
const dyingWait = 5 * time.Second

// Begin registers a run in dir and, for a top-level turn, records the files
// as they are now. It never fails the turn: what went wrong is kept in the
// record. It waits while the project's files are being restored. ctx is the
// run's: once it is cancelled the run is on its way out. End must follow.
func (m *Manager) Begin(ctx context.Context, session, id, dir string, top bool) *Turn {
	t := m.Join(ctx, session, id, dir, top)
	m.Take(t)
	return t
}

// Join is the first half of Begin: the run counts as one that works in dir.
// It is nil where no snapshots can be taken.
func (m *Manager) Join(ctx context.Context, session, id, dir string, top bool) *Turn {
	if m.Unsupported(dir) != "" {
		return nil
	}
	t := &Turn{session: session, id: id, dir: dir, top: top, ctx: ctx, shared: map[string]bool{}}
	m.mu.Lock()
	m.joined++
	t.nth = m.joined
	m.active[t] = struct{}{} // unresolved: every restore sees it as busy
	m.mu.Unlock()
	return t
}

// Take is the second half of Begin, and the one that takes time.
func (m *Manager) Take(t *Turn) {
	if t == nil {
		return
	}
	ctx, session, dir := t.ctx, t.session, t.dir
	p, err := m.resolve(ctx, dir)
	m.enter(ctx, t, p)
	if !t.top {
		return
	}
	id := m.recordID(session, t.id)
	t.id = id
	rec := &Record{ID: id, At: time.Now().UTC(), Project: dir}
	if err == nil {
		rec.Project, rec.Root, rec.Store = p.Dir, p.Root, p.Key
		shot := &turnShot{session: session, id: id, what: "before"}
		if err = m.shoot(ctx, p, shot); err == nil {
			st := shot.st
			rec.Before, rec.Excludes, rec.Skipped, rec.Nested = st.Tree, st.Excludes, st.Skipped, st.Nested
		}
	}
	if err != nil {
		rec.Error, t.problem = err.Error(), err
		m.log.Warn("snapshot before turn", "task_id", id, "err", err)
	}
	if err := m.append(context.WithoutCancel(ctx), session, rec, false); err != nil {
		if t.problem == nil {
			t.problem = err
		}
		m.log.Warn("snapshot before turn", "task_id", id, "err", err)
		if rec.Before != "" {
			m.dropRefs(context.WithoutCancel(ctx), rec.Store, session+"/"+id)
		}
		return
	}
	t.recorded = true
	m.mu.Lock()
	t.record = id
	m.mu.Unlock()
}

// Over says that the run changes no more files. The person may be told that
// it is over before End, which must still follow: whoever asks for the
// session's records, a restore and the next turn of the session wait for that.
// What changes from now on is not the turn's.
func (m *Manager) Over(t *Turn) {
	if t == nil {
		return
	}
	if m.IsOver(t) {
		return
	}
	at := time.Time{}
	if t.top {
		at = m.fileClock()
	}
	m.mu.Lock()
	t.over, t.overAt = true, at
	m.mu.Unlock()
}

// IsOver reports whether Over was called.
func (m *Manager) IsOver(t *Turn) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return t.over
}

// settle waits until every turn of a session that is over has its snapshot.
func (m *Manager) settle(session string) {
	for upTo := 0; ; {
		m.mu.Lock()
		if upTo == 0 {
			upTo = m.joined + 1
		}
		if !m.settlingLocked(session, upTo) {
			m.mu.Unlock()
			return
		}
		ch := m.changed
		m.mu.Unlock()
		<-ch
	}
}

// settlingLocked reports whether a turn of session that joined before the nth
// is over and has no snapshot yet. Of two that are both over only the later
// waits.
func (m *Manager) settlingLocked(session string, nth int) bool {
	for o := range m.active {
		if o.nth < nth && o.session == session && o.top && o.over {
			return true
		}
	}
	return false
}

// recordID is the task's id, or for a task that ran before and is resumed
// "<task>-2", "-3", …: each run keeps its own before and after.
func (m *Manager) recordID(session, task string) string {
	l := m.sessionLock(session)
	l.Lock()
	defer l.Unlock()
	f, err := m.load(session)
	if err != nil {
		return task
	}
	id := task
	for n := 2; f.find(id) >= 0; n++ {
		id = fmt.Sprintf("%s-%d", task, n)
	}
	return id
}

// ofTask reports whether r belongs to a task (see recordID).
func (r *Record) ofTask(task string) bool {
	return r.Kind == KindTurn && (r.ID == task || strings.HasPrefix(r.ID, task+"-"))
}

// enter gives a run its project once no restore is writing there and no
// stopped turn of its conversation is still on its way out, and marks the
// turns that overlap.
func (m *Manager) enter(ctx context.Context, t *Turn, p *project) {
	deadline := time.NewTimer(dyingWait)
	defer deadline.Stop()
	late := false
	for {
		m.mu.Lock()
		wait := p != nil && m.restoring[p.Key] || t.top && m.settlingLocked(t.session, t.nth)
		if !wait && !late {
			for o := range m.active {
				if o != t && o.session == t.session && o.top && t.top && o.ctx.Err() != nil {
					wait = true
				}
			}
		}
		if !wait {
			break
		}
		ch := m.changed
		m.mu.Unlock()
		select {
		case <-ch:
		case <-deadline.C:
			late = true
		case <-ctx.Done():
			// The run ends before it touches a file.
			return
		}
	}
	defer m.mu.Unlock()
	t.project = p
	if p == nil {
		t.key = "-"
		return
	}
	t.key = p.Key
	if !t.top {
		return
	}
	for o := range m.active {
		if o != t && o.top && o.key == t.key {
			o.shared[t.session], t.shared[o.session] = true, true
		}
	}
}

// End records the files as the turn left them. It must be called before
// the turn is reported as finished, or Over must.
func (m *Manager) End(ctx context.Context, t *Turn) {
	if t == nil || t.ended {
		return
	}
	t.ended = true
	m.mu.Lock()
	t.over = true
	m.mu.Unlock()
	ctx = context.WithoutCancel(ctx) // a stopped turn has an "after" too
	defer func() {
		m.mu.Lock()
		delete(m.active, t)
		m.broadcastLocked()
		m.mu.Unlock()
	}()
	if !t.recorded || t.project == nil {
		return
	}
	l := m.sessionLock(t.session)
	l.Lock()
	defer l.Unlock()
	f, err := m.load(t.session)
	i := -1
	if err == nil {
		i = f.find(t.id)
	}
	if i < 0 {
		// The session was deleted while the turn was stopping.
		return
	}
	rec := f.Records[i]
	if rec.Before != "" {
		shot := &turnShot{session: t.session, id: t.id, what: "after", before: rec.Before, over: t.overAt}
		err := m.shoot(ctx, t.project, shot)
		if err != nil {
			rec.Error, t.problem = err.Error(), err
			m.log.Warn("snapshot after turn", "task_id", t.id, "err", err)
		} else {
			st := shot.st
			rec.After = st.Tree
			rec.Files, rec.Insertions, rec.Deletions = shot.stats.files, shot.stats.insertions, shot.stats.deletions
			rec.Late = shot.late
			t.inserted, t.deleted = rec.Insertions, rec.Deletions
			rec.Skipped, rec.Nested = mergeSkipped(rec.Skipped, st.Skipped), mergeNames(rec.Nested, st.Nested)
		}
	}
	m.mu.Lock()
	for s := range t.shared {
		rec.SharedWith = append(rec.SharedWith, s)
	}
	m.mu.Unlock()
	slices.Sort(rec.SharedWith)
	if _, err := os.Stat(filepath.Dir(m.recordsPath(t.session))); err != nil {
		return // deleted meanwhile; Forget drops the refs
	}
	if err := m.save(t.session, f); err != nil {
		t.problem = err
		m.log.Warn("snapshot after turn", "task_id", t.id, "err", err)
	}
}

func mergeSkipped(a, b []Skipped) []Skipped {
	for _, s := range b {
		if !slices.Contains(a, s) {
			a = append(a, s)
		}
	}
	return a
}

func mergeNames(a, b []string) []string {
	for _, s := range b {
		if !slices.Contains(a, s) {
			a = append(a, s)
		}
	}
	return a
}

// errOff is wrapped by the errors of a project whose snapshots are off.
var errOff = errors.New("snapshots of this project are off")

// maxSlow is how often a project's snapshots may take too long before they
// stay off until the daemon restarts.
const maxSlow = 3

// tooSlow turns a project's snapshots off after one took too long, and takes
// one in the background, where no turn waits for it. The first snapshot of a
// large project reads every file; those after it are quick. When one within
// the usual time works then, they are on again. err is what happened.
func (m *Manager) tooSlow(s *store, p *project, err error) {
	why := func(until string) string { return until + ": " + err.Error() }
	const restart = " until the daemon restarts"
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slow++
	if s.slow > maxSlow {
		s.off = why(restart)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.bg.Err() != nil {
		s.off = why(restart)
		return
	}
	s.off = why(" while one is taken in the background")
	m.bgDone.Add(1)
	go func() {
		defer m.bgDone.Done()
		off := why(restart)
		if err := s.lock(m.bg); err == nil {
			for _, budget := range []time.Duration{m.limits.Prepare, m.limits.Time} {
				if _, err = s.snapshot(m.bg, p, budget, false); err != nil {
					break
				}
			}
			s.unlock()
			// Any other reason is for the next turn to find and report.
			if !errors.Is(err, errTooSlow) {
				off = ""
			}
		}
		s.mu.Lock()
		s.off = off
		s.mu.Unlock()
	}()
}

// snap takes a snapshot and, still holding the store, hands it to use.
func (m *Manager) snap(ctx context.Context, p *project, budget time.Duration, safety bool, use func(*store, *state) error) (*state, error) {
	s := m.store(p.Key)
	s.mu.Lock()
	off := s.off
	s.mu.Unlock()
	if off != "" && !safety {
		return nil, errs.Errorf("%w%s", errOff, off)
	}
	if err := s.lock(ctx); err != nil {
		return nil, err
	}
	defer s.unlock()
	s.begins()
	st, err := s.snapshot(ctx, p, budget, safety)
	if errors.Is(err, errTooSlow) && !safety {
		m.tooSlow(s, p, err)
	}
	if err != nil {
		return nil, err
	}
	if use != nil {
		if err := use(s, st); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// append adds a record, dropping the oldest past the limit. undo makes it
// the restore /rewind undo takes back.
func (m *Manager) append(ctx context.Context, session string, rec *Record, undo bool) error {
	l := m.sessionLock(session)
	l.Lock()
	defer l.Unlock()
	f, err := m.load(session)
	if err != nil {
		return err
	}
	f.Records = append(f.Records, rec)
	if undo {
		f.Undo = rec.ID
	}
	var old []*Record
	if n := len(f.Records) - m.limits.Turns; n > 0 {
		old = f.Records[:n]
		f.Records = slices.Clone(f.Records[n:])
	}
	if err := m.save(session, f); err != nil {
		return err
	}
	for _, r := range old {
		m.dropRefs(ctx, r.Store, session+"/"+r.ID)
	}
	return nil
}

// dropRefs forgets snapshots of one store, and the store with its last one.
func (m *Manager) dropRefs(ctx context.Context, key, sub string) {
	if !storeKeyRE.MatchString(key) || m.noGit != nil {
		return
	}
	s := m.store(key)
	if !s.exists() {
		return
	}
	if err := s.lock(ctx); err != nil {
		m.log.Warn("drop snapshots", "store", key, "err", err)
		return
	}
	defer s.unlock()
	left, err := s.drop(ctx, sub)
	switch {
	case err != nil:
		m.log.Warn("drop snapshots", "store", key, "err", err)
	case left == 0:
		if err := os.RemoveAll(s.path); err != nil {
			m.log.Warn("remove snapshot store", "store", key, "err", err)
		}
	default:
		_ = os.WriteFile(s.garbagePath(), nil, 0o600)
	}
}

// Forget drops everything kept for a session. Call it before the session's
// folder is removed.
func (m *Manager) Forget(ctx context.Context, session string) {
	if !refPartRE.MatchString(session) {
		return
	}
	ctx = context.WithoutCancel(ctx)
	l := m.sessionLock(session)
	l.Lock()
	defer l.Unlock()
	f, err := m.load(session)
	if err != nil {
		m.log.Warn("drop snapshots", "session_id", session, "err", err)
		f = &recordFile{}
	}
	keys := map[string]bool{}
	for _, r := range f.Records {
		keys[r.Store] = true
	}
	if err != nil { // unreadable records: look everywhere
		for _, k := range m.storeKeys() {
			keys[k] = true
		}
	}
	for k := range keys {
		m.dropRefs(ctx, k, session)
	}
	_ = os.Remove(m.recordsPath(session))
}

// storeKeys lists the stores on disk.
func (m *Manager) storeKeys() []string {
	entries, _ := os.ReadDir(filepath.Join(m.dir, "snapshots"))
	var keys []string
	for _, e := range entries {
		if k, ok := strings.CutSuffix(e.Name(), ".git"); ok && storeKeyRE.MatchString(k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// Stores returns the folders of the stores on disk, each with the project
// folder it is about.
func (m *Manager) Stores() map[string]string {
	out := map[string]string{}
	for _, k := range m.storeKeys() {
		path := m.store(k).path
		var meta storeMeta
		if b, err := disk.ReadFile(filepath.Join(path, "onlybash.json")); err == nil && json.Unmarshal(b, &meta) == nil {
			out[path] = meta.Root
		}
	}
	return out
}

// Records returns a session's records, oldest first, and the id of the
// restore that can be undone.
func (m *Manager) Records(session string) ([]*Record, string, error) {
	m.settle(session)
	l := m.sessionLock(session)
	l.Lock()
	defer l.Unlock()
	f, err := m.load(session)
	if err != nil {
		return nil, "", err
	}
	undo := f.Undo
	if i := f.find(undo); i < 0 || f.Records[i].Before == "" {
		undo = ""
	}
	return f.Records, undo, nil
}

// Turns answers questions about a session's recorded turns.
type Turns struct {
	recs []*Record
	full bool // older records may have been dropped
	// CanUndo: the last restore can be taken back.
	CanUndo bool
	UndoAt  time.Time // when that restore was
}

// Lines are how many lines an ended turn added to files and took out.
func (t *Turn) Lines() (inserted, deleted int) {
	if t == nil {
		return 0, 0
	}
	return t.inserted, t.deleted
}

// Turns reads a session's records.
func (m *Manager) Turns(session string) (*Turns, error) {
	recs, undo, err := m.Records(session)
	if err != nil {
		return nil, err
	}
	t := &Turns{recs: recs, full: len(recs) >= m.limits.Turns, CanUndo: undo != ""}
	for _, r := range recs {
		if r.ID == undo {
			t.UndoAt = r.At
		}
	}
	return t, nil
}

// Project is the folder of the latest recorded turn, or "".
func (t *Turns) Project() string {
	for i := len(t.recs) - 1; i >= 0; i-- {
		if p := t.recs[i].Project; p != "" {
			return p
		}
	}
	return ""
}

// Changes sums what a task's runs changed. The error says why the files
// cannot be taken back to before it.
func (t *Turns) Changes(task string) (files, insertions, deletions int, err error) {
	first := -1
	for i, r := range t.recs {
		if r.ofTask(task) {
			if first < 0 {
				first = i
			}
			files, insertions, deletions = files+r.Files, insertions+r.Insertions, deletions+r.Deletions
		}
	}
	if first < 0 {
		return 0, 0, 0, noRecord(t.full, len(t.recs))
	}
	return files, insertions, deletions, usable(t.recs[first:])
}

// Unfinished reports whether what a task changed is not known, although its files
// can be put back: a run of it was cut short.
func (t *Turns) Unfinished(task string) bool {
	return slices.ContainsFunc(t.recs, func(r *Record) bool { return r.ofTask(task) && r.Before != "" && r.After == "" })
}

// noRecord says that a prompt has no snapshot, and when older ones were
// dropped, that it may be gone.
func noRecord(full bool, kept int) error {
	if full {
		return unavailable("no snapshot of this prompt is left: only the newest %d of a conversation are kept", kept)
	}
	return unavailable("no snapshot was taken for this prompt")
}
