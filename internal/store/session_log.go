package store

// Per-session event logs, the way Claude Code keeps one JSONL transcript per
// session under ~/.claude/projects/<project>/<session>.jsonl (see
// research/claude-code-agent-ux/session-storage.md): each OnlyBash session
// owns <root>/<sessionID>/events.jsonl. Stream frames (model.delta,
// model.restart) are kept only as a bounded tail per task, enough to repaint
// a reconnecting client; of live output (tool.output) only the newest event of
// a running call is kept; record events are kept. A reader whose cursor is
// below the retained window is told once with an events.gap event (PRD-029).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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
	// outputs are the output events at the end of the file, which later ones
	// replace in place; they start at outputsAt and the file ends at size.
	outputs   []outputLine
	outputsAt int64
	size      int64
}

type outputLine struct {
	call string
	line []byte
}

// NewSessionLogs returns the event logs below root, keeping at most
// deltaBytes of stream frames per task (DefaultDeltaBytes when <= 0).
func NewSessionLogs(root string, deltaBytes int) *SessionLogs {
	if deltaBytes <= 0 {
		deltaBytes = DefaultDeltaBytes
	}
	return &SessionLogs{Root: root, DeltaBytes: deltaBytes, files: make(map[string]*sessionLog)}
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
		f = &sessionLog{path: path, deltaBytes: l.DeltaBytes, firstSeq: map[string]int64{}, frameBytes: map[string]int{}}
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
// check.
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
	file, base, err := f.openLocked()
	if err != nil {
		return err
	}
	defer file.Close() // a second Close after a write is harmless
	var buf []byte     // the file's content from base on
	outputs := slices.Clone(f.outputs)
	flush := func() {
		for _, o := range outputs {
			buf = append(buf, o.line...)
		}
		outputs = nil
	}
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
		if isOutputEvent(ev) || ev.Type == "tool.end" {
			call := eventCall(ev)
			outputs = slices.DeleteFunc(outputs, func(o outputLine) bool { return o.call == call })
		}
		if isOutputEvent(ev) {
			outputs = append(outputs, outputLine{call: eventCall(ev), line: line})
		} else {
			flush()
			buf = append(buf, line...)
		}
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
	outputsAt, kept := base+int64(len(buf)), outputs
	flush()
	f.outputs = nil // unknown until the write succeeds
	if _, err := file.WriteAt(buf, base); err != nil {
		return err
	}
	size := base + int64(len(buf))
	if size < f.size {
		if err := file.Truncate(size); err != nil {
			return err
		}
	}
	if err := file.Close(); err != nil { // before a compaction renames over it
		return err
	}
	f.outputs, f.outputsAt, f.size = kept, outputsAt, size
	for task := range touched {
		if f.frameBytes[task] > f.deltaBytes {
			if err := f.compactLocked(task); err != nil {
				return err
			}
		}
	}
	return nil
}

// openLocked opens the file for writing and returns where to write: at the
// output events that end it, else at its end. Hold f.mu.
func (f *sessionLog) openLocked() (*os.File, int64, error) {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return nil, 0, err
	}
	file, err := os.OpenFile(f.path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, 0, err
	}
	fi, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, 0, err
	}
	if len(f.outputs) == 0 || fi.Size() != f.size {
		f.outputs, f.size = nil, fi.Size()
		return file, fi.Size(), nil
	}
	return file, f.outputsAt, nil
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
// is amortised over many appends. Only the task's own lines are decoded: the
// rest of a long session's log is copied as it is. Hold f.mu.
func (f *sessionLog) compactLocked(task string) error {
	data, err := os.ReadFile(f.path)
	if err != nil {
		return err
	}
	if n := len(data); n > 0 && data[n-1] != '\n' {
		data = append(data, '\n') // cut off by a crash; readers skip it
	}
	bound := f.deltaBytes / 2
	if bound < 1 {
		bound = 1
	}
	type taskLine struct {
		start, end int
		seq        int64
		frame      bool
		output     bool
		call       string // of a tool.output or tool.end
	}
	id, err := json.Marshal(task)
	if err != nil {
		return err
	}
	mark := append([]byte(`"task_id":`), id...)
	var lines []taskLine
	for at := 0; at < len(data); {
		i := bytes.Index(data[at:], mark)
		if i < 0 {
			break
		}
		start := at + bytes.LastIndexByte(data[at:at+i], '\n') + 1
		end := at + i + bytes.IndexByte(data[at+i:], '\n') + 1
		at = end
		var ev core.Event
		if json.Unmarshal(data[start:end], &ev) != nil || ev.TaskID != task {
			continue
		}
		l := taskLine{start: start, end: end, seq: ev.Seq, frame: core.EventIsStreamFrame(&ev), output: isOutputEvent(&ev)}
		if l.output || ev.Type == "tool.end" {
			l.call = eventCall(&ev)
		}
		lines = append(lines, l)
	}
	// Newest first: decide which frames to keep, and drop live output that a
	// newer event or the call's end replaced.
	drop := make([]bool, len(lines))
	kept := 0
	done := map[string]bool{}
	for i := len(lines) - 1; i >= 0; i-- {
		if call := lines[i].call; call != "" {
			drop[i] = lines[i].output && done[call]
			done[call] = true
		}
		if !lines[i].frame {
			continue
		}
		n := lines[i].end - lines[i].start
		if kept > 0 && kept+n > bound {
			drop[i] = true
			continue
		}
		kept += n
	}
	var first int64
	out, from := data[:0], 0 // the kept bytes move down in place
	for i, l := range lines {
		if drop[i] {
			out = append(out, data[from:l.start]...)
			from = l.end
			continue
		}
		if first == 0 || l.seq < first {
			first = l.seq
		}
	}
	out = append(out, data[from:]...)
	f.outputs = nil // the lines move
	if err := writeFileAtomic(f.path, out); err != nil {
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
	path, err := l.Path(sessionID)
	if err != nil {
		return nil, err
	}
	return readEventFile(path)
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
	events, err := readEventFile(f.path)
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
		return writeFileAtomic(f.path, buf)
	}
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
