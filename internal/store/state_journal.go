package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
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
// to another is left out.

// journalFrom is the size of a state file from which on it has a journal.
var journalFrom = 1 << 20

func journalPath(state string) string { return state + ".journal" }

// stateJournal is what the last save left. Guarded by Memory.save.
type stateJournal struct {
	base        string // saved_at of the state file, as in JSON; "": write it whole
	whole, size int64  // of the state file and of its journal
	seqs        map[string]int64
	schedules   []byte
}

type journalHead struct {
	Version int       `json:"version"`
	Base    time.Time `json:"base"`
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
	allSchedules, err := scheduleBytes(schedules)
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
		b = append([]byte(`{"version":1,"base":`+j.base+"}\n"), b...)
	}
	if err := appendAt(journalPath(m.path), j.size, b); err != nil {
		return err
	}
	j.size += int64(len(b))
	j.seqs, j.schedules = eventSeq, allSchedules
	if j.size > j.whole {
		j.base = ""
	}
	return nil
}

// startJournal is called when the state file was written whole, at savedAt. It
// reports whether the next saves go to a journal.
func (m *Memory) startJournal(savedAt []byte, size int, eventSeq map[string]int64, schedules []*core.Schedule) bool {
	m.journal = stateJournal{}
	_ = os.Remove(journalPath(m.path)) // it names an older file: harmless if it stays
	if m.logs == nil || size < journalFrom {
		return false
	}
	all, err := scheduleBytes(schedules)
	if err != nil {
		return false
	}
	m.journal = stateJournal{base: string(savedAt), whole: int64(size), seqs: eventSeq, schedules: all}
	return true
}

func scheduleBytes(schedules []*core.Schedule) ([]byte, error) {
	schedules = slices.Clone(schedules)
	slices.SortFunc(schedules, func(a, b *core.Schedule) int { return bytes.Compare([]byte(a.ID), []byte(b.ID)) })
	if len(schedules) == 0 {
		return []byte("[]"), nil
	}
	return json.Marshal(schedules)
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

// replayJournal brings a state file up to date with its journal. A last line
// that a crash cut off counts as not saved.
func (s *memorySnapshot) replayJournal(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	head, rest, whole := bytes.Cut(data, []byte{'\n'})
	var h journalHead
	if !whole || json.Unmarshal(head, &h) != nil || h.Version != 1 || !h.Base.Equal(s.SavedAt) {
		return nil
	}
	var lines []journalLine
	for len(rest) > 0 {
		var b []byte
		if b, rest, whole = bytes.Cut(rest, []byte{'\n'}); !whole {
			break
		}
		var l journalLine
		if err := json.Unmarshal(b, &l); err != nil {
			if len(rest) == 0 {
				break
			}
			return errs.Errorf("line %d of %s: %w", len(lines)+2, path, err)
		}
		lines = append(lines, l)
	}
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
	return nil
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
