package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// The state file holds every conversation, so writing it whole at each save
// costs more with every turn there ever was (card #481). Once it is large, a
// save adds what changed to a journal beside it, one line for each save, and
// the file is written again when the journal is as long as the file, when a
// conversation is deleted, and when the store closes. A small file is written whole, as before. The journal
// names the state file that it goes on from by its saved_at; one that belongs
// to another is kept under another name.

// journalFrom is the size of a state file from which on it has a journal.
var journalFrom = 1 << 20

func journalPath(state string) string { return state + ".journal" }

// journaledVersion marks a state file that may have a journal. Versions that
// know no journal refuse it (from v0.8.165 on) and change nothing: they would
// bring back what was changed since, such as a permission mode. At no moment
// does a journal with something in it stand beside a file marked
// snapshotVersion, which they read.
const journaledVersion = 2

// journalFormat is the version of the journal itself.
const journalFormat = 1

// A new kind of record needs a new journalFormat: a line has only what changed
// of it, which a version that does not know it cannot put together.

// stateStep is called after each step of a save on the disk; a test looks
// there what a kill would leave.
var stateStep = func() {}

// stateJournal is what the last save left. Guarded by Memory.save.
type stateJournal struct {
	base        string // saved_at of the state file, as in JSON; "": write it whole
	whole, size int64  // of the state file and of its journal
	seqs        map[string]int64
	schedules   []byte
	left        string    // base of the journal on disk; the next whole file has all of it
	stamped     time.Time // the last saved_at
	closing     bool      // no journal any more
	kept        string    // where the journal of another state file is now
}

// stamp is the saved_at of the next whole file. No two are the same, however
// coarse the clock is.
func (j *stateJournal) stamp() ([]byte, error) {
	now := time.Now().UTC()
	if !now.After(j.stamped) && j.stamped.Sub(now) < time.Minute {
		now = j.stamped.Add(time.Nanosecond)
	}
	j.stamped = now
	return json.Marshal(now)
}

// KeptJournal is the new name of a journal that belonged to no state file here
// when the store was opened, "" without one.
func (m *Memory) KeptJournal() string { return m.journal.kept }

type journalHead struct {
	Version int       `json:"version"`
	Base    time.Time `json:"base"`
	Fields  string    `json:"fields"` // as in the state file
}

// journalLine is what one save changed: the records that are new or other
// ones, by their name in the state file, and the ids of those that are gone.
type journalLine struct {
	memorySnapshot
	Gone map[string][]string `json:"gone"`
}

// kindNames are the names of the records in the state file.
var kindNames = map[byte]string{'a': "agents", 's': "sessions", 't': "tasks", 'f': "artifacts", 'c': "checkpoints", 'w': "workflow_runs"}

// stateChange gathers a journal line.
type stateChange struct {
	records map[string][]json.RawMessage
	gone    map[string][]string
}

// findGone notes the records of the last save that the store no longer has, and
// takes them out of the cache.
func (c *stateChange) findGone(cache map[encKey]encoded, agents []*core.Agent, sessions []*core.Session, tasks []*core.Task,
	artifacts []*core.Artifact, checkpoints []*core.Checkpoint, runs []*core.WorkflowRun) {
	here := make(map[encKey]bool, len(cache))
	for _, r := range agents {
		here[encKey{'a', r.ID}] = true
	}
	for _, r := range sessions {
		here[encKey{'s', r.ID}] = true
	}
	for _, r := range tasks {
		here[encKey{'t', r.ID}] = true
	}
	for _, r := range artifacts {
		here[encKey{'f', r.ID}] = true
	}
	for _, r := range checkpoints {
		here[encKey{'c', r.ID}] = true
	}
	for _, r := range runs {
		here[encKey{'w', r.ID}] = true
	}
	for key := range cache {
		if !here[key] {
			c.gone[kindNames[key.kind]] = append(c.gone[kindNames[key.kind]], key.id)
			delete(cache, key)
		}
	}
}

// addToJournal writes the change as a line. An error leaves the journal as it was;
// the caller then writes the state file whole.
func (m *Memory) addToJournal(c *stateChange, eventSeq map[string]int64, schedules []*core.Schedule) error {
	j := &m.journal
	line := map[string]any{}
	for name, raws := range c.records {
		line[name] = raws
	}
	seqs := map[string]int64{}
	for id, n := range eventSeq {
		if old, ok := j.seqs[id]; !ok || old != n {
			seqs[id] = n
		}
	}
	if len(seqs) > 0 {
		line["event_seq"] = seqs
	}
	for id := range j.seqs {
		if _, ok := eventSeq[id]; !ok {
			c.gone["event_seq"] = append(c.gone["event_seq"], id)
		}
	}
	if len(c.gone) > 0 {
		line["gone"] = c.gone
	}
	allSchedules, err := m.scheduleBytes(schedules)
	if err != nil {
		return err
	}
	if !bytes.Equal(allSchedules, j.schedules) {
		line["schedules"] = json.RawMessage(allSchedules) // always all of them
	}
	b, err := json.Marshal(line)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if j.size == 0 {
		b = append(fmt.Appendf(nil, `{"version":%d,"base":%s,"fields":%q}`+"\n", journalFormat, j.base, m.unknown.mark()), b...)
	}
	j.left = j.base
	if err := appendAt(journalPath(m.path), j.size, b); err != nil {
		return err
	}
	stateStep()
	j.size += int64(len(b))
	j.seqs, j.schedules = eventSeq, allSchedules
	if j.size > j.whole {
		j.base = ""
	}
	return nil
}

// startJournal is called when the state file was written whole, at savedAt, to
// have a journal. It reports whether the next saves go there.
func (m *Memory) startJournal(savedAt []byte, size int, eventSeq map[string]int64, schedules []*core.Schedule) bool {
	all, err := m.scheduleBytes(schedules)
	if err != nil {
		return false
	}
	j := &m.journal
	j.base, j.whole, j.size, j.seqs, j.schedules = string(savedAt), int64(size), 0, eventSeq, all
	return true
}

// writeWhole writes the state file, whose data begins with its version, and
// removes the journal, all of which is in data. journal says that a new one
// begins. plain reports that every version can read the file.
func writeWhole(path string, data []byte, journal bool) (plain bool, err error) {
	_, err = os.Lstat(journalPath(path))
	old := !errors.Is(err, fs.ErrNotExist)
	mark := byte('0' + snapshotVersion)
	if journal || old {
		mark = '0' + journaledVersion
	}
	data[versionAt] = mark
	if err := writeFileAtomic(path, data, journal || old); err != nil {
		return false, err
	}
	stateStep()
	if !old {
		return !journal, nil
	}
	// The file names the old journal as folded: it is harmless if it stays,
	// but then the mark stays too.
	if err := removeJournal(path); err != nil {
		return false, nil
	}
	stateStep()
	if journal {
		return false, nil
	}
	if err := markPlain(path); err != nil {
		return false, nil
	}
	stateStep()
	return true, nil
}

// versionAt is where the digit of the version is in a state file.
const versionAt = len(`{"version":`)

// markPlain changes the one byte that says that there may be a journal.
func markPlain(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteAt([]byte{'0' + snapshotVersion}, int64(versionAt))
	return errors.Join(err, f.Close())
}

func removeJournal(state string) error {
	err := disk.Remove(journalPath(state))
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return errors.Join(err, os.Truncate(journalPath(state), 0))
}

func (m *Memory) scheduleBytes(schedules []*core.Schedule) ([]byte, error) {
	schedules = slices.Clone(schedules)
	sort.Slice(schedules, func(i, j int) bool { return schedules[i].ID < schedules[j].ID })
	if len(schedules) == 0 {
		return []byte("[]"), nil
	}
	if m.unknown == nil {
		return json.Marshal(schedules)
	}
	raws := make([]json.RawMessage, len(schedules))
	for i, s := range schedules {
		raw, err := json.Marshal(s)
		if err == nil {
			raws[i], err = m.unknown.into(encKey{'h', s.ID}, raw)
		}
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(raws)
}

// appendAt writes b behind the first size bytes of the file. When the disk does
// not take all of it, nothing of it stays.
func appendAt(path string, size int64, b []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err == nil && size > 0 && fi.Size() != size {
		err = errs.Errorf("%s has %d bytes, not %d", path, fi.Size(), size)
	}
	if err == nil && size == 0 {
		err = f.Truncate(0)
	}
	if err != nil {
		f.Close()
		return err
	}
	if _, err := f.WriteAt(b, size); err != nil {
		return errors.Join(err, f.Truncate(size), f.Close())
	}
	return f.Close()
}

// What a journal is to the state file beside it.
const (
	noJournal      = iota // none, or none that a save had finished writing
	journalGoesOn         // from this file
	journalFolded         // this file has it all: a kill came before its removal
	journalOfOther        // from another file
)

type foundJournal struct {
	kind  int
	base  time.Time
	lines []journalLine
}

// readJournal reads a journal. The line at the end that a kill cut off, the
// first with its head or another one, was not saved; anything else that cannot
// be read is an error.
func readJournal(path string) (foundJournal, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return foundJournal{}, nil
	}
	if err != nil {
		return foundJournal{}, err
	}
	head, rest, whole := bytes.Cut(data, []byte{'\n'})
	if !whole {
		return foundJournal{}, nil
	}
	var h journalHead
	if err := json.Unmarshal(head, &h); err != nil {
		return foundJournal{}, errs.Errorf("line 1 of %s: %w", path, err)
	}
	if h.Version > journalFormat {
		return foundJournal{}, newerFormat(path, h.Version, journalFormat)
	}
	if h.Version != journalFormat || h.Base.IsZero() {
		return foundJournal{}, errs.Errorf("line 1 of %s is not the head of a journal", path)
	}
	found := foundJournal{kind: journalOfOther, base: h.Base}
	for len(rest) > 0 {
		var b []byte
		if b, rest, whole = bytes.Cut(rest, []byte{'\n'}); !whole {
			break
		}
		var l journalLine
		if err := json.Unmarshal(b, &l); err != nil {
			return foundJournal{}, errs.Errorf("line %d of %s: %w", len(found.lines)+2, path, err)
		}
		l.findUnknown(b, h.Fields)
		found.lines = append(found.lines, l)
	}
	if len(found.lines) == 0 {
		found.kind = noJournal
	}
	return found, nil
}

var errNewerFormat = errors.New("written by a newer onlybash")

func newerFormat(path string, has, reads int) error {
	return errs.Errorf("%s was %w (format %d, this one reads %d); nothing was changed: install that version again, or a newer one", path, errNewerFormat, has, reads)
}

func journalProblem(path string, err error) error {
	if errors.Is(err, errNewerFormat) {
		return err
	}
	return errs.Errorf("the list of conversations, %s, is %w (%v); nothing was changed. To go on without it run `onlybash daemon new-state`: it keeps the files under other names and starts with an empty list", path, ErrDamaged, err)
}

// compare finds out what the journal is to s.
func (f *foundJournal) compare(s *memorySnapshot) {
	switch {
	case f.kind == noJournal:
	case f.base.Equal(s.SavedAt):
		f.kind = journalGoesOn
	case s.Folded != nil && f.base.Equal(*s.Folded):
		f.kind = journalFolded
	}
}

// left is the base of the journal that the next whole file will contain.
func (f *foundJournal) left() string {
	if f.kind != journalGoesOn && f.kind != journalFolded {
		return ""
	}
	b, _ := json.Marshal(f.base)
	return string(b)
}

// settle gives the journal of another file a new name, which it returns:
// something in it may be missing here.
func (f *foundJournal) settle(state string) (string, error) {
	if f.kind != journalOfOther {
		return "", nil
	}
	name := state + otherJournal + time.Now().UTC().Format("20060102T150405.000000000")
	if err := disk.Rename(journalPath(state), name); err != nil {
		return "", errs.Errorf("%s belongs to another list of conversations than %s, and it cannot be kept under another name: %w", journalPath(state), state, err)
	}
	return name, nil
}

const otherJournal = ".journal.other-"

// KeptJournals are the journals that belonged to no state file at path.
func KeptJournals(path string) []string {
	entries, _ := os.ReadDir(filepath.Dir(path))
	var kept []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), filepath.Base(path)+otherJournal) {
			kept = append(kept, filepath.Join(filepath.Dir(path), e.Name()))
		}
	}
	return kept
}

// HasJournal reports whether there is a journal, or a state file marked to have
// one.
func HasJournal(path string) bool {
	if _, err := os.Lstat(journalPath(path)); err == nil {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, versionAt+2)
	_, err = io.ReadFull(f, head)
	return err == nil && string(head) == fmt.Sprintf(`{"version":%d,`, journaledVersion)
}

// FoldJournal brings the state file at path into the form that every version
// reads, with what a daemon that was killed left in the journal. No daemon may
// run. folded reports that there was something to do. A journal of another
// file is kept under the name kept.
func FoldJournal(path string) (folded bool, kept string, err error) {
	if !HasJournal(path) {
		return false, "", nil
	}
	snap, found, err := readSnapshot(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, "", err
	}
	if kept, err = found.settle(path); err != nil || snap == nil {
		return false, kept, err
	}
	snap.Folded = nil
	if found.left() != "" {
		snap.Folded = &found.base
	}
	stamp := stateJournal{stamped: snap.SavedAt}
	if _, err := stamp.stamp(); err != nil {
		return false, kept, err
	}
	snap.SavedAt = stamp.stamped
	snap.unknown = snap.unknown.tidy()
	data, err := snap.encode()
	if err != nil {
		return false, kept, err
	}
	plain, err := writeWhole(path, data, false)
	if err == nil && !plain {
		err = errs.Errorf("%s cannot be removed", journalPath(path))
	}
	return err == nil, kept, err
}

// replay brings a state file up to date with its journal.
func (s *memorySnapshot) replay(lines []journalLine) {
	s.Agents = replayed(s.Agents, lines, "agents", func(l *journalLine) []*core.Agent { return l.Agents }, func(r *core.Agent) string { return r.ID })
	s.Sessions = replayed(s.Sessions, lines, "sessions", func(l *journalLine) []*core.Session { return l.Sessions }, func(r *core.Session) string { return r.ID })
	s.Tasks = replayed(s.Tasks, lines, "tasks", func(l *journalLine) []*core.Task { return l.Tasks }, func(r *core.Task) string { return r.ID })
	s.Artifacts = replayed(s.Artifacts, lines, "artifacts", func(l *journalLine) []*core.Artifact { return l.Artifacts }, func(r *core.Artifact) string { return r.ID })
	s.Checkpoints = replayed(s.Checkpoints, lines, "checkpoints", func(l *journalLine) []*core.Checkpoint { return l.Checkpoints }, func(r *core.Checkpoint) string { return r.ID })
	s.WorkflowRuns = replayed(s.WorkflowRuns, lines, "workflow_runs", func(l *journalLine) []*core.WorkflowRun { return l.WorkflowRuns }, func(r *core.WorkflowRun) string { return r.ID })
	if s.EventSeq == nil {
		s.EventSeq = map[string]int64{}
	}
	for _, l := range lines {
		s.replayUnknown(&l)
		for id, n := range l.EventSeq {
			s.EventSeq[id] = n
		}
		for _, id := range l.Gone["event_seq"] {
			delete(s.EventSeq, id)
		}
		if l.Schedules != nil {
			s.Schedules = l.Schedules
		}
	}
}

func replayed[T any](have []*T, lines []journalLine, name string, of func(*journalLine) []*T, id func(*T) string) []*T {
	at := make(map[string]int, len(have))
	for i, r := range have {
		at[id(r)] = i
	}
	for i := range lines {
		for _, r := range of(&lines[i]) {
			if k, ok := at[id(r)]; ok {
				have[k] = r
				continue
			}
			at[id(r)] = len(have)
			have = append(have, r)
		}
		for _, gone := range lines[i].Gone[name] {
			if k, ok := at[gone]; ok {
				have[k] = nil
				delete(at, gone)
			}
		}
	}
	return slices.DeleteFunc(have, func(r *T) bool { return r == nil })
}

// journalAside moves the journal of a damaged state file with it.
func journalAside(path, aside string) error {
	err := disk.Rename(journalPath(path), journalPath(aside))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
