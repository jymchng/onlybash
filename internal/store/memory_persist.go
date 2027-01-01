package store

// A Memory store that outlives its process. The per-user daemon is restarted
// to apply settings (`onlybash restart`), on `onlybash update` and when it
// exits idle; without this every session, with its agent (provider and
// model) and its tasks, was lost then, and `onlybash --resume` answered 404.
// The store is saved as JSON when it has changed (StartAutosave) and on
// Close, and read back by OpenMemoryFile. Transcripts already live on disk
// under ~/.onlybash/sessions; this keeps the records that point at them.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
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
	Folded      *time.Time         `json:"folded,omitempty"` // state_journal.go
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
	// Fields marks the fields that the writer knows (unknown_fields.go).
	Fields  string `json:"fields,omitempty"`
	unknown *unknownRecords
}

// rawSnapshot is the encoded form built from cached per-record JSON. It
// marshals to exactly the memorySnapshot layout.
type rawSnapshot struct {
	Version      int               `json:"version"`
	SavedAt      time.Time         `json:"saved_at"`
	Folded       *time.Time        `json:"folded,omitempty"`
	Fields       string            `json:"fields,omitempty"`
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

// InterruptedError is the error of a task that was running when the daemon
// stopped.
const InterruptedError = "The OnlyBash daemon stopped while this turn ran (restart, update or idle exit)."

// OpenMemoryFile returns a Memory store saved to path, restored from it when
// the file exists. Tasks that were still running are marked failed (they
// cannot continue in a new process) and their sessions stopped, so they can
// be resumed. A file that is damaged (ErrDamaged), that cannot be read, or that
// a newer version wrote, is left alone and no store returned: an empty one
// would be saved over it.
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
	snap, found, err := readSnapshot(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if m.journal.kept, err = found.settle(path); err != nil {
		return nil, err
	}
	m.journal.left = found.left()
	if snap == nil {
		return m, nil
	}
	m.journal.stamped = snap.SavedAt
	m.unknown = snap.unknown.tidy()
	m.restore(snap)
	m.keepGood(false)
	return m, nil
}

// ErrDamaged is a state file that holds no conversations this or a newer
// version can read.
var ErrDamaged = errors.New("damaged")

// readSnapshot changes nothing. It also says what the journal beside the file is.
func readSnapshot(path string) (*memorySnapshot, foundJournal, error) {
	found, journalErr := readJournal(journalPath(path))
	data, err := disk.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && journalErr != nil {
			err = journalProblem(path, journalErr)
		}
		return nil, found, err
	}
	var snap memorySnapshot
	err = json.Unmarshal(data, &snap)
	if snap.Version > journaledVersion { // also when its records do not decode
		return nil, found, newerFormat(path, snap.Version, journaledVersion)
	}
	if err != nil || snap.Version != snapshotVersion && snap.Version != journaledVersion {
		if err == nil {
			err = errs.Errorf("format %d", snap.Version)
		}
		return nil, found, errs.Errorf("the list of conversations, %s, is %w (%v); nothing was changed. To go on without it run `onlybash daemon new-state`: it keeps this file under another name and starts with an empty list", path, ErrDamaged, err)
	}
	if journalErr != nil {
		return nil, found, journalProblem(path, journalErr)
	}
	snap.findUnknown(data, snap.Fields)
	found.compare(&snap)
	if found.kind == journalGoesOn {
		snap.replay(found.lines)
	}
	return &snap, found, nil
}

// SetDamagedAside renames a damaged state file, so that the next daemon starts
// with an empty one, and returns its new name. Any other file stays.
func SetDamagedAside(path string) (string, error) {
	_, _, err := readSnapshot(path)
	switch {
	case err == nil:
		return "", errs.Errorf("%s is not damaged; nothing was changed", path)
	case errors.Is(err, fs.ErrNotExist):
		return "", errs.Errorf("there is no %s; nothing was changed", path)
	case !errors.Is(err, ErrDamaged):
		return "", err
	}
	aside := path + ".bad-" + time.Now().UTC().Format("20060102T150405")
	if err := disk.Rename(path, aside); err != nil && !errors.Is(err, fs.ErrNotExist) { // only the journal may be left
		return aside, err
	}
	return aside, journalAside(path, aside)
}

// OpenMemoryFileWithSessionLogs is OpenMemoryFile with events kept in
// per-session logs below sessionsRoot (<sessionsRoot>/<sessionID>/events.jsonl,
// PRD-029) instead of in the snapshot. Stream frames are bounded per task;
// record events are kept. Events already in the snapshot are migrated into
// the logs once, de-duplicated by event id.
func OpenMemoryFileWithSessionLogs(path, sessionsRoot string, deltaBytes int) (*Memory, error) {
	m, openErr := openMemoryFile(path)
	if m == nil {
		return nil, openErr
	}
	m.logs = NewSessionLogs(sessionsRoot, deltaBytes)
	// The first start that counts spending adds up what is in the events.
	_, statErr := os.Stat(filepath.Join(filepath.Dir(path), SpendingFile))
	if err := m.hydrateSessionLogs(statErr != nil); err != nil {
		if len(m.events) > 0 {
			m.logs = nil // not moved: they stay in the state file until the next start
		}
		return m, err
	}
	err := m.openSpending() // may add up the events of finished runs
	m.mu.Lock()
	m.unloadFinishedLocked()
	m.mu.Unlock()
	return m, errors.Join(openErr, err)
}

// hydrateSessionLogs merges the snapshot's events into the per-session logs
// (migration and de-duplication) and rebuilds the live event set from them. The
// events of finished tasks stay where they are, unless all is set: read at once,
// those of all conversations were most of what a daemon ever held (card #530).
func (m *Memory) hydrateSessionLogs(all bool) error {
	if err := m.migrateEvents(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()
	var events []*core.Event
	seqs, first, frames, unloaded := map[string]int64{}, map[string]int64{}, map[string]int{}, map[string][]string{}
	err := m.logs.eachLine(func(log string, line []byte) {
		// Nothing else of an event that stays there is looked at.
		var head struct {
			TaskID string `json:"task_id"`
			Seq    int64  `json:"seq"`
			Type   string `json:"type"`
		}
		if json.Unmarshal(line, &head) != nil {
			return // damaged tail from a crash
		}
		id := head.TaskID
		if id != "" {
			// A crash between an event write and the next snapshot save can leave the
			// log ahead of the saved event_seq; never hand out a sequence twice.
			seqs[id] = max(seqs[id], head.Seq)
			if first[id] == 0 || head.Seq < first[id] {
				first[id] = head.Seq
			}
		}
		if t := m.tasks[id]; !all && t != nil && t.State.Terminal() {
			if !slices.Contains(unloaded[id], log) {
				unloaded[id] = append(unloaded[id], log)
			}
			return
		}
		var e core.Event
		if json.Unmarshal(line, &e) != nil {
			return
		}
		if id != "" && core.EventIsStreamFrame(&e) {
			frames[id] += eventLineLen(&e)
		}
		// The commands ended with the process that ran them.
		if !isOutputEvent(&e) {
			events = append(events, &e)
		}
	})
	if err != nil {
		return err
	}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].TaskID != events[j].TaskID {
			return events[i].TaskID < events[j].TaskID
		}
		return events[i].Seq < events[j].Seq
	})
	for id, seq := range seqs {
		m.eventSeq[id] = max(m.eventSeq[id], seq)
	}
	m.events, m.firstSeq, m.streamBytes, m.unloaded = events, first, frames, unloaded
	m.rebuildIndexesLocked()
	m.saved = "" // the snapshot no longer carries events: write it back
	return nil
}

// migrateEvents writes the events of a state file from before the session logs
// into those, except the ones that are there.
func (m *Memory) migrateEvents() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.events) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	err := m.logs.eachLine(func(_ string, line []byte) {
		var e struct {
			ID string `json:"event_id"`
		}
		if json.Unmarshal(line, &e) == nil {
			seen[e.ID] = true
		}
	})
	if err != nil {
		return err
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
	}
	for sid, evs := range migrate {
		if err := m.logs.AppendAll(sid, evs); err != nil {
			return err
		}
	}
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
				m.interrupted = append(m.interrupted, cutTask{t.ID, t.State})
				t.State = next
				t.Error = core.InterruptedText(InterruptedError, "")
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
	m.noteCheckpointsLocked()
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

// cutTask is a task that a restore found running, and in which state.
type cutTask struct {
	id  string
	was core.TaskState
}

// FinishInterrupted ends the event stream of every task that the restore found
// running, so a client that follows one learns that it is over, and returns those
// tasks. why (and its log) replaces the reason, when the last daemon is known to
// have died. A task whose own end is in its log ended before the daemon did, and
// only the last save is missing: it keeps that end. Call it once, before the store
// is used. said, if not nil, gives the answer that was being written, from the
// events of the task's conversation, for a client that prints it (-p).
func (m *Memory) FinishInterrupted(why, log string, said func(*core.Task, []*core.Event) string) (cut []*core.Task) {
	m.mu.Lock()
	ids := m.interrupted
	m.interrupted = nil
	m.mu.Unlock()
	logs := map[string][]*core.Event{}
	for _, c := range ids {
		m.mu.Lock()
		t := m.tasks[c.id]
		if t == nil {
			m.mu.Unlock()
			continue
		}
		sid := t.SessionID
		m.mu.Unlock()
		if _, ok := logs[sid]; !ok && sid != "" {
			logs[sid], _, _ = m.SessionEvents(context.Background(), sid) // unreadable: cut short, as far as is known
		}
		m.mu.Lock()
		if finishAsLogged(t, c.was, logs[sid]) {
			t.Version++
			m.mu.Unlock()
			continue
		}
		if why != "" {
			t.Error = core.InterruptedText(why, log)
			t.Version++
		}
		ev := &core.Event{
			// The crash may have lost the last events that a client has seen;
			// one that resumes after them must still get this one.
			Seq: m.eventSeq[t.ID] + 10_000,
			ID:  core.NewID(core.PrefixEvent), TaskID: t.ID, SessionID: t.SessionID,
			Type: "task.failed", At: core.Now(),
			Data: map[string]any{"error": t.Error, core.EventInterrupted: true},
		}
		t = cloneTask(t)
		m.mu.Unlock()
		if said != nil {
			if part := said(t, logs[sid]); part != "" {
				ev.Data["partial_output"] = part
			}
		}
		cut = append(cut, t)
		_ = m.AppendEvent(context.Background(), ev)
	}
	return cut
}

// finishAsLogged gives a task the end that its own run wrote to the log, if any.
func finishAsLogged(t *core.Task, was core.TaskState, events []*core.Event) bool {
	for _, ev := range slices.Backward(events) {
		if ev.TaskID != t.ID {
			continue
		}
		end := core.TaskCompleted
		text, _ := ev.Data["output"].(string)
		switch ev.Type {
		case "task.completed":
			t.Result, t.Error = text, ""
		case "task.cancelled":
			if len(ev.Data) == 0 {
				return false // asked for, and not known to have been heard
			}
			end, t.Error = core.TaskCancelled, "cancelled"
		case "task.started", "turn.start", "tool.start", "model.delta", "task.failed":
			return false
		default: // such as a snapshot that came after the end
			continue
		}
		if running, err := was.TransitionTo(core.TaskRunning); err == nil {
			was = running // the state was saved before it began
		}
		next, err := was.TransitionTo(end)
		if err != nil {
			return false
		}
		at := ev.At
		t.State, t.FinishedAt = next, &at
		return true
	}
	return false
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
	defer m.texts.use()()
	m.mu.RLock()
	print, deletes := m.fingerprintLocked(), m.deletes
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
	away := make([]awayTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks, away = append(tasks, t), append(away, m.texts.away[t.ID])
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
	// With a journal only what changed is written: the file is not put together,
	// and the encodings need not be kept.
	journal := m.journal.base != ""
	change := &stateChange{records: map[string][]json.RawMessage{}, gone: map[string][]string{}}
	next := m.encodeSpare
	switch {
	case journal:
		next = cache
	case next == nil:
		next = make(map[encKey]encoded, len(cache)+16)
	}
	m.encodeSpare = nil
	m.encodes = 0
	enc := func(key encKey, v any) (json.RawMessage, error) {
		if hit, ok := cache[key]; ok && hit.rec == v && (journal || hit.raw != nil) {
			if journal {
				return nil, nil
			}
			next[key] = hit
			return hit.raw, nil
		}
		raw, err := json.Marshal(v)
		if err == nil {
			raw, err = m.unknown.into(key, raw)
		}
		if err != nil {
			return nil, err
		}
		m.encodes++
		if journal {
			next[key] = encoded{rec: v}
			change.records[kindNames[key.kind]] = append(change.records[kindNames[key.kind]], raw)
			return raw, nil
		}
		next[key] = encoded{v, raw}
		return raw, nil
	}
	savedAt, err := m.journal.stamp()
	if err != nil {
		return err
	}
	var out *stateOut
	if !journal {
		if out, err = newStateOut(m.path); err != nil {
			return err
		}
		defer out.drop()
		out.text(`{"version":1,"saved_at":` + string(savedAt))
		if m.journal.left != "" {
			out.text(`,"folded":` + m.journal.left)
		}
		out.text(`,"fields":"` + m.unknown.mark() + `"`)
	}
	// each saves a list of records. In a file that will have a journal their
	// encodings are of no use once they are written.
	each := func(name string, n int, one func(i int) (json.RawMessage, error), key func(i int) encKey, at func(int, recordPlace)) error {
		if journal {
			for i := range n {
				if _, err := one(i); err != nil {
					return err
				}
			}
			return nil
		}
		return out.list(name, n, func(i int) (json.RawMessage, error) {
			raw, err := one(i)
			if k := key(i); m.logs != nil && out.n >= int64(journalFrom) && !m.journal.closing {
				next[k] = encoded{rec: next[k].rec}
			}
			return raw, err
		}, at)
	}
	var wrote []savedTask // the tasks whose records this save writes, or copies
	ofTask := func(i int) (json.RawMessage, error) {
		t := tasks[i]
		if a := away[i]; a.short == t { // it is not whole in memory
			if journal {
				return nil, nil // and has not changed
			}
			next[encKey{'t', t.ID}] = encoded{rec: t}
			raw, _, err := m.texts.raw(a)
			if errors.Is(err, errTextGone) {
				slog.Error("the texts of a finished task are lost", "task_id", t.ID, "err", err)
				if raw, err = json.Marshal(t); err == nil {
					raw, err = m.unknown.into(encKey{'t', t.ID}, raw)
				}
			}
			return raw, err
		}
		raw, err := enc(encKey{'t', t.ID}, t)
		if journal && raw != nil {
			wrote = append(wrote, savedTask{task: t})
		}
		return raw, err
	}
	for _, list := range []struct {
		name string
		n    int
		one  func(i int) (json.RawMessage, error)
		key  func(i int) encKey
		at   func(int, recordPlace)
	}{
		{"agents", len(agents), func(i int) (json.RawMessage, error) { return enc(encKey{'a', agents[i].ID}, agents[i]) },
			func(i int) encKey { return encKey{'a', agents[i].ID} }, nil},
		{"sessions", len(sessions), func(i int) (json.RawMessage, error) { return enc(encKey{'s', sessions[i].ID}, sessions[i]) },
			func(i int) encKey { return encKey{'s', sessions[i].ID} }, nil},
		{"tasks", len(tasks), ofTask, func(i int) encKey { return encKey{'t', tasks[i].ID} },
			func(i int, p recordPlace) { wrote = append(wrote, savedTask{tasks[i], p}) }},
		{"events", len(events), func(i int) (json.RawMessage, error) { return enc(encKey{'e', events[i].ID}, events[i]) },
			func(i int) encKey { return encKey{'e', events[i].ID} }, nil},
		{"artifacts", len(artifacts), func(i int) (json.RawMessage, error) { return enc(encKey{'f', artifacts[i].ID}, artifacts[i]) },
			func(i int) encKey { return encKey{'f', artifacts[i].ID} }, nil},
		{"checkpoints", len(checkpoints), func(i int) (json.RawMessage, error) { return enc(encKey{'c', checkpoints[i].ID}, checkpoints[i]) },
			func(i int) encKey { return encKey{'c', checkpoints[i].ID} }, nil},
		{"workflow_runs", len(runs), func(i int) (json.RawMessage, error) { return enc(encKey{'w', runs[i].ID}, runs[i]) },
			func(i int) encKey { return encKey{'w', runs[i].ID} }, nil},
	} {
		if list.name == "workflow_runs" && list.n == 0 {
			continue
		}
		if err := each(list.name, list.n, list.one, list.key, list.at); err != nil {
			return err
		}
	}
	m.encodeCache = next
	if journal {
		if len(cache) > len(agents)+len(sessions)+len(tasks)+len(artifacts)+len(checkpoints)+len(runs) {
			change.findGone(cache, agents, sessions, tasks, artifacts, checkpoints, runs)
		}
		// What a person deletes must not stay in the file.
		fold := len(change.gone["sessions"])+len(change.gone["tasks"]) > 0
		if !fold {
			wrote, err = m.addToJournal(change, wrote, eventSeq, schedules)
		}
		if fold || err != nil {
			m.journal.base = "" // the whole file, which says what is wrong if anything is
			return m.saveState()
		}
		m.putAway(wrote)
	} else {
		seqJSON, err := json.Marshal(eventSeq)
		if err != nil {
			return err
		}
		out.text(`,"event_seq":`)
		_, _ = out.Write(seqJSON)
		if len(schedules) > 0 {
			all, err := m.scheduleBytes(schedules)
			if err != nil {
				return err
			}
			out.text(`,"schedules":`)
			_, _ = out.Write(all)
		}
		_, _ = out.Write(m.unknown.appendLists(nil))
		out.text("}")
		clear(cache) // lets go of the records replaced or deleted since
		m.encodeSpare = cache
		begins := m.logs != nil && out.n >= int64(journalFrom) && !m.journal.closing
		_, err = out.done(begins, func(put func() error) error {
			// Nobody reads a text while the files change under their names.
			m.texts.files.Lock()
			defer m.texts.files.Unlock()
			m.texts.shut()
			if err := put(); err != nil {
				return err
			}
			m.placesAre(wrote)
			return nil
		})
		if err != nil {
			return err
		}
		if _, err := os.Lstat(journalPath(m.path)); errors.Is(err, fs.ErrNotExist) {
			m.journal.left = ""
		}
		if begins && m.startJournal(savedAt, out.n, eventSeq, schedules) {
			m.encodeSpare = nil
			for key, e := range m.encodeCache {
				m.encodeCache[key] = encoded{rec: e.rec}
			}
			m.putAway(wrote)
		}
	}
	m.mu.Lock()
	m.saved = print
	m.unloadFinishedLocked()
	m.mu.Unlock()
	if !journal {
		m.keepGood(deletes != m.goodDeletes)
		m.goodDeletes = deletes
	}
	return nil
}

// StartAutosave saves the store every interval while it changes, until ctx
// ends. report, unless nil, hears how each save went: nil when nothing is
// left to save.
func (m *Memory) StartAutosave(ctx context.Context, interval time.Duration, report func(error)) {
	if m.path == "" {
		return
	}
	wake := make(chan struct{}, 1)
	m.mu.Lock()
	m.newTask = wake
	m.mu.Unlock()
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-wake:
				// A crash must not lose a prompt that was just sent, nor,
				// a moment later, the task's first changes.
				if err := m.Save(); report != nil {
					report(err)
				}
				time.Sleep(200 * time.Millisecond)
			}
			if err := m.Save(); report != nil {
				report(err)
			}
		}
	}()
}

// writeFileAtomic replaces a file. sync has its content on the disk before.
func writeFileAtomic(path string, data []byte, sync bool) error {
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
	if sync {
		if err := tmp.Sync(); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return disk.Rename(tmp.Name(), path)
}
