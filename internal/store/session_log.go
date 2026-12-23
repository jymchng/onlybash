package store

// Per-session event logs, the way Claude Code keeps one JSONL transcript per
// session under ~/.claude/projects/<project>/<session>.jsonl (see
// research/claude-code-agent-ux/session-storage.md): each OnlyBash session
// owns <root>/<sessionID>/events.jsonl. Stream frames (model.delta,
// model.restart) are kept only as a bounded tail per task, enough to repaint
// a reconnecting client; record events are kept. A reader whose cursor is
// below the retained window is told once with an events.gap event (PRD-029).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
)

const (
	// DefaultDeltaBytes bounds the stream-frame tail kept per task.
	DefaultDeltaBytes = 64 << 10

	sessionEventsFile = "events.jsonl"

	// unassignedLog holds the events of tasks without a session.
	unassignedLog = "_unassigned"
)

// SessionLogs is the on-disk event log of every session below Root. A nil or
// zero value is not usable; call NewSessionLogs.
type SessionLogs struct {
	Root string
	// DeltaBytes bounds stream frames per task; <= 0 keeps every frame.
	DeltaBytes int

	mu    sync.Mutex
	files map[string]*sessionLog

	// write puts bytes in a file; tests make it fail half way.
	write func(*os.File, []byte) (int, error)
}

type sessionLog struct {
	mu         sync.Mutex
	path       string
	deltaBytes int
	loaded     bool
	// firstSeq is the oldest retained sequence per task (1 means nothing
	// was dropped).
	firstSeq map[string]int64
	// frameBytes is the retained stream-frame bytes per task.
	frameBytes map[string]int
	// pending are the lines that could not be written yet; they go before
	// any new one.
	pending []byte
	write   func(*os.File, []byte) (int, error)
}

// NewSessionLogs returns the event logs below root, keeping at most
// deltaBytes of stream frames per task (DefaultDeltaBytes when <= 0).
func NewSessionLogs(root string, deltaBytes int) *SessionLogs {
	if deltaBytes <= 0 {
		deltaBytes = DefaultDeltaBytes
	}
	return &SessionLogs{Root: root, DeltaBytes: deltaBytes, files: make(map[string]*sessionLog), write: (*os.File).Write}
}

// Path is the session's event file: <root>/<sessionID>/events.jsonl.
func (l *SessionLogs) Path(sessionID string) (string, error) {
	if sessionID == "" || sessionID == "." || sessionID == ".." || strings.ContainsAny(sessionID, `/\`) {
		return "", fmt.Errorf("session log: unsafe session id %q", sessionID)
	}
	return filepath.Join(l.Root, sessionID, sessionEventsFile), nil
}

func (l *SessionLogs) log(sessionID string) (*sessionLog, error) {
	path, err := l.Path(sessionID)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.files == nil {
		l.files = make(map[string]*sessionLog)
	}
	f := l.files[sessionID]
	if f == nil {
		f = &sessionLog{path: path, deltaBytes: l.DeltaBytes, firstSeq: map[string]int64{}, frameBytes: map[string]int{}, write: l.write}
		l.files[sessionID] = f
	}
	return f, nil
}

// Append writes one event to its session's log and applies the stream-frame
// bound.
func (l *SessionLogs) Append(sessionID string, ev *core.Event) error {
	return l.AppendAll(sessionID, []*core.Event{ev})
}

// AppendAll writes events in order with one file handle and one compaction
// check. Events the disk does not take are kept for the next call and for
// Flush, which reports the error: nothing that happens is lost to a full disk.
func (l *SessionLogs) AppendAll(sessionID string, evs []*core.Event) error {
	if len(evs) == 0 {
		return nil
	}
	f, err := l.log(sessionID)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.loadLocked(); err != nil {
		return err
	}
	var buf []byte
	touched := map[string]bool{}
	for _, ev := range evs {
		if ev == nil {
			continue
		}
		line, err := json.Marshal(ev)
		if err != nil {
			return fmt.Errorf("session log: encode event: %w", err)
		}
		line = append(line, '\n')
		buf = append(buf, line...)
		if ev.TaskID != "" {
			if f.firstSeq[ev.TaskID] == 0 || ev.Seq < f.firstSeq[ev.TaskID] {
				f.firstSeq[ev.TaskID] = ev.Seq
			}
			if core.EventIsStreamFrame(ev) {
				f.frameBytes[ev.TaskID] += len(line)
				touched[ev.TaskID] = true
			}
		}
	}
	if len(buf) == 0 {
		return nil
	}
	f.pending = append(f.pending, buf...)
	if f.flushLocked() != nil {
		f.boundPendingLocked()
		return nil
	}
	for task := range touched {
		if f.frameBytes[task] > f.deltaBytes && f.compactLocked(task) != nil {
			f.frameBytes[task] = f.deltaBytes / 2 // again after as much more
		}
	}
	return nil
}

// flushLocked writes the pending lines. Hold f.mu.
func (f *sessionLog) flushLocked() error {
	if len(f.pending) == 0 {
		return nil
	}
	if err := appendFile(f.path, f.pending, f.write); err != nil {
		return err
	}
	f.pending = nil
	return nil
}

// maxPending is how much a log keeps before it lets go of the stream frames,
// which only repaint a reply that is in the conversation anyway.
const maxPending = 1 << 20

func (f *sessionLog) boundPendingLocked() {
	if len(f.pending) <= maxPending {
		return
	}
	var keep []byte
	for line := range bytes.Lines(f.pending) {
		var ev core.Event
		if json.Unmarshal(line, &ev) != nil || !core.EventIsStreamFrame(&ev) {
			keep = append(keep, line...)
		}
	}
	f.pending = keep
}

// Flush writes what could not be written before, for every session.
func (l *SessionLogs) Flush() error {
	l.mu.Lock()
	logs := slices.Collect(maps.Values(l.files))
	l.mu.Unlock()
	var last error
	for _, f := range logs {
		f.mu.Lock()
		if err := f.flushLocked(); err != nil {
			last = err
		}
		f.mu.Unlock()
	}
	return last
}

// appendFile adds data to the end of a file, or leaves the file as it was:
// half a line would spoil the next one too.
func appendFile(path string, data []byte, write func(*os.File, []byte) (int, error)) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	// A line cut by a crash, or by a disk that then refused to be truncated
	// too, must not take the next one with it.
	if last := make([]byte, 1); fi.Size() > 0 {
		if _, err := f.ReadAt(last, fi.Size()-1); err == nil && last[0] != '\n' {
			data = append([]byte("\n"), data...)
		}
	}
	_, err = write(f, data)
	if err := errors.Join(err, f.Close()); err != nil {
		_ = os.Truncate(path, fi.Size())
		return err
	}
	return nil
}

// loadLocked scans the file once to learn what is retained. Hold f.mu.
func (f *sessionLog) loadLocked() error {
	if f.loaded {
		return nil
	}
	events, err := readEventFile(f.path)
	if err != nil {
		return err
	}
	f.firstSeq = map[string]int64{}
	f.frameBytes = map[string]int{}
	for _, ev := range events {
		if ev.TaskID == "" {
			continue
		}
		if f.firstSeq[ev.TaskID] == 0 || ev.Seq < f.firstSeq[ev.TaskID] {
			f.firstSeq[ev.TaskID] = ev.Seq
		}
		if core.EventIsStreamFrame(ev) {
			f.frameBytes[ev.TaskID] += eventLineLen(ev)
		}
	}
	f.loaded = true
	return nil
}

// compactLocked drops the oldest stream frames of task until half the bound
// remains, then rewrites the file atomically. Keeping half means a compaction
// is amortised over many appends. Hold f.mu.
func (f *sessionLog) compactLocked(task string) error {
	events, err := readEventFile(f.path)
	if err != nil {
		return err
	}
	bound := f.deltaBytes / 2
	if bound < 1 {
		bound = 1
	}
	// Newest first: decide which frames to keep.
	keep := make([]bool, len(events))
	kept := 0
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.TaskID == task && core.EventIsStreamFrame(ev) {
			n := eventLineLen(ev)
			if kept > 0 && kept+n > bound {
				continue
			}
			kept += n
		}
		keep[i] = true
	}
	var buf []byte
	var first int64
	for i, ev := range events {
		if !keep[i] {
			continue
		}
		if ev.TaskID == task && (first == 0 || ev.Seq < first) {
			first = ev.Seq
		}
		line, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		buf = append(buf, line...)
		buf = append(buf, '\n')
	}
	if err := writeFileAtomic(f.path, buf); err != nil {
		return err
	}
	if first == 0 {
		delete(f.firstSeq, task)
	} else {
		f.firstSeq[task] = first
	}
	f.frameBytes[task] = kept
	return nil
}

// Load returns the session's retained events in file order.
func (l *SessionLogs) Load(sessionID string) ([]*core.Event, error) {
	f, err := l.log(sessionID)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.eventsLocked()
}

// eventsLocked is the file and what is still to be written to it. Hold f.mu.
func (f *sessionLog) eventsLocked() ([]*core.Event, error) {
	events, err := readEventFile(f.path)
	if err != nil || len(f.pending) == 0 {
		return events, err
	}
	more, err := readEvents(bytes.NewReader(f.pending))
	return append(events, more...), err
}

// LoadAll returns every session's retained events, keyed by session id.
func (l *SessionLogs) LoadAll() (map[string][]*core.Event, error) {
	out := map[string][]*core.Event{}
	entries, err := os.ReadDir(l.Root)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		path, err := l.Path(e.Name())
		if err != nil {
			continue
		}
		if _, err := os.Stat(path); err != nil {
			continue
		}
		evs, err := readEventFile(path)
		if err != nil {
			return nil, err
		}
		out[e.Name()] = evs
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, f := range l.files {
		f.mu.Lock()
		if len(f.pending) > 0 {
			out[id], err = f.eventsLocked()
		}
		f.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// FirstSeq is the oldest retained sequence for a task, 0 when it has no
// retained event.
func (l *SessionLogs) FirstSeq(sessionID, taskID string) int64 {
	f, err := l.log(sessionID)
	if err != nil {
		return 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.loadLocked(); err != nil {
		return 0
	}
	return f.firstSeq[taskID]
}

// Delete removes a session's event file (PurgeSession).
func (l *SessionLogs) Delete(sessionID string) error {
	path, err := l.Path(sessionID)
	if err != nil {
		return err
	}
	l.mu.Lock()
	delete(l.files, sessionID)
	l.mu.Unlock()
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// dropTasks removes the tasks' events from a log that others share; one left
// empty is removed.
func (l *SessionLogs) dropTasks(sessionID string, tasks map[string]bool) error {
	f, err := l.log(sessionID)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.loadLocked(); err != nil {
		return err
	}
	found := false
	for task := range tasks {
		if f.firstSeq[task] != 0 {
			found = true
			delete(f.firstSeq, task)
			delete(f.frameBytes, task)
		}
	}
	if !found {
		return nil
	}
	events, err := f.eventsLocked()
	if err != nil {
		return err
	}
	var buf []byte
	for _, ev := range events {
		if tasks[ev.TaskID] {
			continue
		}
		line, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		buf = append(append(buf, line...), '\n')
	}
	if len(buf) > 0 {
		if err := writeFileAtomic(f.path, buf); err != nil {
			return err
		}
		f.pending = nil
		return nil
	}
	f.pending = nil
	if err := os.Remove(f.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_ = os.Remove(filepath.Dir(f.path))
	return nil
}

// readEventFile decodes a JSONL event file; a missing file is empty, and a
// damaged final line (a crash mid-append) is dropped.
func readEventFile(path string) ([]*core.Event, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readEvents(f)
}

func readEvents(f io.Reader) ([]*core.Event, error) {
	var out []*core.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		var ev core.Event
		if err := json.Unmarshal(line, &ev); err != nil {
			continue // damaged tail from a crash
		}
		out = append(out, &ev)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func eventLineLen(ev *core.Event) int {
	line, err := json.Marshal(ev)
	if err != nil {
		return 0
	}
	return len(line) + 1
}
