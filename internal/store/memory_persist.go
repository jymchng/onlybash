package store

// A Memory store that outlives its process. The per-user daemon is restarted
// to apply settings (`onlybash restart`), on `onlybash update` and when it
// exits idle; without this every session, with its agent (provider and
// model) and its tasks, was lost then, and `onlybash --resume` answered 404.
// The store is saved as JSON when it has changed (StartAutosave) and on
// Close, and read back by OpenMemoryFile. Transcripts already live on disk
// under ~/.onlybash/sessions; this keeps the records that point at them.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

const snapshotVersion = 1

// encKey identifies a cached encoding by record kind and id. A struct key
// allocates nothing.
type encKey struct {
	kind byte
	id   string
}

// encoded is the JSON of one record. Records are replaced, never changed in
// place, so it holds while the store has the same pointer; keeping the pointer
// here also keeps its address from being used again.
type encoded struct {
	rec any
	raw json.RawMessage
}

// memorySnapshot is the saved form of a Memory store.
type memorySnapshot struct {
	Version     int                `json:"version"`
	SavedAt     time.Time          `json:"saved_at"`
	Agents      []*core.Agent      `json:"agents"`
	Sessions    []*core.Session    `json:"sessions"`
	Tasks       []*core.Task       `json:"tasks"`
	Events      []*core.Event      `json:"events"`
	EventSeq    map[string]int64   `json:"event_seq"`
	Artifacts   []*core.Artifact   `json:"artifacts"`
	Checkpoints []*core.Checkpoint `json:"checkpoints"`
	// WorkflowRuns are kept as they were: the workflow driver decides how
	// a run that was running continues (PRD-022).
	WorkflowRuns []*core.WorkflowRun `json:"workflow_runs,omitempty"`
	Schedules    []*core.Schedule    `json:"schedules,omitempty"` // PRD-063
}

// rawSnapshot is the encoded form built from cached per-record JSON. It
// marshals to exactly the memorySnapshot layout.
type rawSnapshot struct {
	Version      int               `json:"version"`
	SavedAt      time.Time         `json:"saved_at"`
	Agents       []json.RawMessage `json:"agents"`
	Sessions     []json.RawMessage `json:"sessions"`
	Tasks        []json.RawMessage `json:"tasks"`
	Events       []json.RawMessage `json:"events"`
	EventSeq     map[string]int64  `json:"event_seq"`
	Artifacts    []json.RawMessage `json:"artifacts"`
	Checkpoints  []json.RawMessage `json:"checkpoints"`
	WorkflowRuns []json.RawMessage `json:"workflow_runs,omitempty"`
	Schedules    []json.RawMessage `json:"schedules,omitempty"`
}

// interruptedError is the error of a task that was running when the daemon
// stopped.
const interruptedError = "the daemon stopped while this task ran (restart, update or idle exit); its conversation is kept: resume it to continue"

// OpenMemoryFile returns a Memory store saved to path, restored from it when
// the file exists. Tasks that were still running are marked failed (they
// cannot continue in a new process) and their sessions stopped, so they can
// be resumed. A damaged file is moved aside and an empty store returned.
func OpenMemoryFile(path string) (*Memory, error) {
	m, err := openMemoryFile(path)
	if m != nil {
		err = errors.Join(err, m.openSpending())
	}
	return m, err
}

func openMemoryFile(path string) (*Memory, error) {
	m := NewMemory()
	m.path = path
	m.saved = m.fingerprintLocked() // nothing to save until something changes
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	var snap memorySnapshot
	if err := json.Unmarshal(data, &snap); err != nil || snap.Version != snapshotVersion {
		aside := path + ".bad-" + time.Now().UTC().Format("20060102T150405")
		_ = os.Rename(path, aside)
		if err == nil {
			err = fmt.Errorf("version %d", snap.Version)
		}
		return m, fmt.Errorf("session state %s unreadable (%v); moved to %s, starting empty", path, err, aside)
	}
	m.restore(&snap)
	return m, nil
}

// OpenMemoryFileWithSessionLogs is OpenMemoryFile with events kept in
// per-session logs below sessionsRoot (<sessionsRoot>/<sessionID>/events.jsonl,
// PRD-029) instead of in the snapshot. Stream frames are bounded per task;
// record events are kept. Events already in the snapshot are migrated into
// the logs once, de-duplicated by event id.
func OpenMemoryFileWithSessionLogs(path, sessionsRoot string, deltaBytes int) (*Memory, error) {
	m, openErr := openMemoryFile(path)
	if m == nil {
		m = NewMemory()
		m.path = path
	}
	m.logs = NewSessionLogs(sessionsRoot, deltaBytes)
	if err := m.hydrateSessionLogs(); err != nil {
		return m, err
	}
	err := m.openSpending() // may add up the events of finished runs
	m.mu.Lock()
	m.unloadFinishedLocked()
	m.mu.Unlock()
	return m, errors.Join(openErr, err)
}

// hydrateSessionLogs merges the snapshot's events into the per-session logs
// (migration and de-duplication) and rebuilds the live event set from them.
func (m *Memory) hydrateSessionLogs() error {
	all, err := m.logs.LoadAll()
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	seen := make(map[string]bool)
	for _, evs := range all {
		for _, e := range evs {
			seen[e.ID] = true
		}
	}
	migrate := map[string][]*core.Event{}
	for _, e := range m.events {
		if seen[e.ID] {
			continue
		}
		sid := m.sessionOfLocked(e)
		migrate[sid] = append(migrate[sid], e)
	}
	if len(migrate) > 0 {
		m.migrating = true // until Flush has written them all
		for sid, evs := range migrate {
			if err := m.logs.AppendAll(sid, evs); err != nil {
				return err
			}
		}
		if all, err = m.logs.LoadAll(); err != nil {
			return err
		}
	}
	m.events = m.events[:0]
	for _, evs := range all {
		m.events = append(m.events, evs...)
	}
	sort.SliceStable(m.events, func(i, j int) bool {
		if m.events[i].TaskID != m.events[j].TaskID {
			return m.events[i].TaskID < m.events[j].TaskID
		}
		return m.events[i].Seq < m.events[j].Seq
	})
	m.rebuildIndexesLocked()
	// A crash between an event write and the next snapshot save can leave the
	// log ahead of the saved event_seq; never hand out a sequence twice.
	for _, e := range m.events {
		if e.TaskID != "" && e.Seq > m.eventSeq[e.TaskID] {
			m.eventSeq[e.TaskID] = e.Seq
		}
	}
	m.firstSeq = make(map[string]int64)
	m.streamBytes = make(map[string]int)
	for _, e := range m.events {
		if e.TaskID == "" {
			continue
		}
		if m.firstSeq[e.TaskID] == 0 || e.Seq < m.firstSeq[e.TaskID] {
			m.firstSeq[e.TaskID] = e.Seq
		}
		if core.EventIsStreamFrame(e) {
			m.streamBytes[e.TaskID] += eventLineLen(e)
		}
	}
	// The commands ended with the process that ran them. This comes after
	// their sequences were read.
	m.events = slices.DeleteFunc(m.events, isOutputEvent)
	m.rebuildIndexesLocked()
	m.saved = "" // the snapshot no longer carries events: write it back
	return nil
}

// restore rebuilds a Memory from a snapshot.
func (m *Memory) restore(snap *memorySnapshot) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for _, a := range snap.Agents {
		m.agents[a.ID] = a
	}
	for _, t := range snap.Tasks {
		if !t.State.Terminal() {
			if next, err := t.State.TransitionTo(core.TaskFailed); err == nil {
				t.State = next
				t.Error = interruptedError
				t.FinishedAt = &now
				t.Version++
			}
		}
		m.tasks[t.ID] = t
	}
	for _, s := range snap.Sessions {
		switch s.Status {
		case core.SessionStarting, core.SessionRunning, core.SessionBusy, core.SessionStopping, core.SessionPaused:
			s.Status = core.SessionStopped
			s.Version++
		}
		m.sessions[s.ID] = s
	}
	m.events = snap.Events
	for k, v := range snap.EventSeq {
		m.eventSeq[k] = v
	}
	for _, a := range snap.Artifacts {
		m.artifacts[a.ID] = a
	}
	for _, c := range snap.Checkpoints {
		m.checkpoints[c.ID] = c
	}
	for _, r := range snap.WorkflowRuns {
		m.workflowRuns[r.ID] = r
	}
	if len(snap.Schedules) > 0 {
		m.schedules = make(map[string]*core.Schedule, len(snap.Schedules))
		for _, s := range snap.Schedules {
			m.schedules[s.ID] = s
		}
	}
	m.rebuildIndexesLocked()
	m.encodeCache = make(map[encKey]encoded)
	m.saved = m.fingerprintLocked()
}

// fingerprintLocked changes whenever a record is added or updated (every
// update bumps a Version or appends an event). Hold mu.
func (m *Memory) fingerprintLocked() string {
	var tv, sv, av, wv int64
	for _, r := range m.workflowRuns {
		wv += r.Version
	}
	for _, t := range m.tasks {
		tv += t.Version
	}
	for _, s := range m.sessions {
		sv += s.Version
	}
	for _, a := range m.agents {
		av += a.Version
	}
	ev := len(m.events)
	if m.logs != nil {
		ev = 0 // events live in the per-session logs, not the snapshot
	}
	return fmt.Sprintf("%d/%d/%d/%d/%d/%d/%d/%d/%d/%d/%d", len(m.agents), len(m.sessions), len(m.tasks), ev, len(m.artifacts), len(m.checkpoints), tv, sv, av, len(m.workflowRuns), wv) + m.schedulesPrintLocked()
}

// Save writes the store to its file if it changed since the last save. A
// store without a file does nothing.
func (m *Memory) Save() error {
	if m.path == "" {
		return nil
	}
	m.save.Lock()
	defer m.save.Unlock()
	var logErr error
	if m.logs != nil {
		if logErr = m.logs.Flush(); logErr != nil && m.migrating {
			return logErr // the state file still has the only copy of the events
		}
		m.migrating = false
	}
	return errors.Join(m.saveState(), logErr)
}

// saveState writes the state file if it changed. Hold save.
func (m *Memory) saveState() error {
	m.mu.RLock()
	print := m.fingerprintLocked()
	if print == m.saved {
		m.mu.RUnlock()
		return nil
	}
	terminal := make(map[string]bool, len(m.tasks))
	// Copy the record pointer sets under the lock; records are replaced, not
	// mutated, so encoding them after the unlock is safe. Encoded JSON is
	// cached per record, so a save marshals only what changed since the last
	// one, not the whole store.
	agents := make([]*core.Agent, 0, len(m.agents))
	for _, a := range m.agents {
		agents = append(agents, a)
	}
	sessions := make([]*core.Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	tasks := make([]*core.Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
		terminal[t.ID] = t.State.Terminal()
	}
	events := make([]*core.Event, 0, len(m.events))
	for _, e := range m.events {
		if m.pruned[e.ID] {
			continue
		}
		if m.logs != nil {
			continue // the per-session logs own the events
		}
		// A finished task's streamed text is in its result; the deltas
		// only drew the live answer. Live output is in the transcript.
		if (core.EventIsStreamFrame(e) || isOutputEvent(e)) && terminal[e.TaskID] {
			continue
		}
		events = append(events, e)
	}
	artifacts := make([]*core.Artifact, 0, len(m.artifacts))
	for _, a := range m.artifacts {
		artifacts = append(artifacts, a)
	}
	checkpoints := make([]*core.Checkpoint, 0, len(m.checkpoints))
	for _, c := range m.checkpoints {
		checkpoints = append(checkpoints, c)
	}
	runs := make([]*core.WorkflowRun, 0, len(m.workflowRuns))
	for _, r := range m.workflowRuns {
		runs = append(runs, r)
	}
	schedules := make([]*core.Schedule, 0, len(m.schedules))
	for _, s := range m.schedules {
		schedules = append(schedules, s)
	}
	eventSeq := make(map[string]int64, len(m.eventSeq))
	for k, v := range m.eventSeq {
		eventSeq[k] = v
	}
	m.mu.RUnlock()

	cache := m.encodeCache
	if cache == nil {
		cache = make(map[encKey]encoded)
	}
	next := m.encodeSpare
	if next == nil {
		next = make(map[encKey]encoded, len(cache)+16)
	}
	m.encodeSpare = nil
	m.encodes = 0
	enc := func(key encKey, v any) (json.RawMessage, error) {
		if hit, ok := cache[key]; ok && hit.rec == v {
			next[key] = hit
			return hit.raw, nil
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		m.encodes++
		next[key] = encoded{v, raw}
		return raw, nil
	}
	buf := bytes.NewBuffer(m.encBuf[:0])
	buf.WriteString(`{"version":1,"saved_at":`)
	savedAt, err := json.Marshal(time.Now().UTC())
	if err != nil {
		return err
	}
	buf.Write(savedAt)
	writeArray := func(name string, raws []json.RawMessage) {
		buf.WriteString(`,"`)
		buf.WriteString(name)
		buf.WriteString(`":[`)
		for i, raw := range raws {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.Write(raw)
		}
		buf.WriteByte(']')
	}
	raws := make([]json.RawMessage, 0, max(len(agents), len(sessions), len(tasks), len(events), len(artifacts), len(checkpoints), len(runs)))
	for _, a := range agents {
		raw, e := enc(encKey{'a', a.ID}, a)
		if e != nil {
			return e
		}
		raws = append(raws, raw)
	}
	writeArray("agents", raws)
	raws = raws[:0]
	for _, se := range sessions {
		raw, e := enc(encKey{'s', se.ID}, se)
		if e != nil {
			return e
		}
		raws = append(raws, raw)
	}
	writeArray("sessions", raws)
	raws = raws[:0]
	for _, t := range tasks {
		raw, e := enc(encKey{'t', t.ID}, t)
		if e != nil {
			return e
		}
		raws = append(raws, raw)
	}
	writeArray("tasks", raws)
	raws = raws[:0]
	for _, e := range events {
		raw, e2 := enc(encKey{'e', e.ID}, e)
		if e2 != nil {
			return e2
		}
		raws = append(raws, raw)
	}
	writeArray("events", raws)
	buf.WriteString(`,"event_seq":`)
	seqJSON, err := json.Marshal(eventSeq)
	if err != nil {
		return err
	}
	buf.Write(seqJSON)
	raws = raws[:0]
	for _, a := range artifacts {
		raw, e := enc(encKey{'f', a.ID}, a)
		if e != nil {
			return e
		}
		raws = append(raws, raw)
	}
	writeArray("artifacts", raws)
	raws = raws[:0]
	for _, c := range checkpoints {
		raw, e := enc(encKey{'c', c.ID}, c)
		if e != nil {
			return e
		}
		raws = append(raws, raw)
	}
	writeArray("checkpoints", raws)
	if len(runs) > 0 {
		raws = raws[:0]
		for _, r := range runs {
			raw, e := enc(encKey{'w', r.ID}, r)
			if e != nil {
				return e
			}
			raws = append(raws, raw)
		}
		writeArray("workflow_runs", raws)
	}
	if len(schedules) > 0 {
		raws = raws[:0]
		for _, s := range schedules {
			raw, e := json.Marshal(s)
			if e != nil {
				return e
			}
			raws = append(raws, raw)
		}
		writeArray("schedules", raws)
	}
	buf.WriteByte('}')
	data := buf.Bytes()
	m.encBuf = data
	m.encodeCache = next
	clear(cache) // lets go of the records replaced or deleted since
	m.encodeSpare = cache
	if err := writeFileAtomic(m.path, data); err != nil {
		return err
	}
	m.mu.Lock()
	m.saved = print
	m.unloadFinishedLocked()
	m.mu.Unlock()
	return nil
}

// StartAutosave saves the store every interval while it changes, until ctx
// ends. report, unless nil, hears how each save went: nil when nothing is
// left to save.
func (m *Memory) StartAutosave(ctx context.Context, interval time.Duration, report func(error)) {
	if m.path == "" {
		return
	}
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := m.Save(); report != nil {
					report(err)
				}
			}
		}
	}()
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
