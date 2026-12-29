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
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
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
	write func(f *os.File, b []byte, at int64) (int, error)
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
	pending []logLine
	// outputs are the output events at the end of the file, which later ones
	// replace in place; they start at outputsAt and the file ends at size.
	outputs   []logLine
	outputsAt int64
	size      int64
	// cut, unless negative, is where the file ends: a write stopped behind
	// it and the disk refused to take that back.
	cut    int64
	places taskPlaces
	write  func(*os.File, []byte, int64) (int, error)
}

// logLine is one event as it stands in the file.
type logLine struct {
	call   string // of a tool.output or tool.end
	output bool
	frame  bool
	data   []byte
}

// NewSessionLogs returns the event logs below root, keeping at most
// deltaBytes of stream frames per task (DefaultDeltaBytes when <= 0).
func NewSessionLogs(root string, deltaBytes int) *SessionLogs {
	if deltaBytes <= 0 {
		deltaBytes = DefaultDeltaBytes
	}
	return &SessionLogs{Root: root, DeltaBytes: deltaBytes, files: make(map[string]*sessionLog), write: (*os.File).WriteAt}
}

// Path is the session's event file: <root>/<sessionID>/events.jsonl.
func (l *SessionLogs) Path(sessionID string) (string, error) {
	if sessionID == "" || sessionID == "." || sessionID == ".." || strings.ContainsAny(sessionID, `/\`) {
		return "", errs.Errorf("session log: unsafe session id %q", sessionID)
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
		f = &sessionLog{path: path, deltaBytes: l.DeltaBytes, firstSeq: map[string]int64{}, frameBytes: map[string]int{}, write: l.write, cut: -1}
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
	touched := map[string]bool{}
	for _, ev := range evs {
		if ev == nil {
			continue
		}
		line, err := json.Marshal(ev)
		if err != nil {
			return errs.Errorf("session log: encode event: %w", err)
		}
		l := logLine{output: isOutputEvent(ev), frame: core.EventIsStreamFrame(ev), data: append(line, '\n')}
		if l.output || ev.Type == "tool.end" {
			l.call = eventCall(ev)
			f.pending = replaced(f.pending, l.call)
		}
		f.pending = append(f.pending, l)
		if ev.TaskID != "" {
			if f.firstSeq[ev.TaskID] == 0 || ev.Seq < f.firstSeq[ev.TaskID] {
				f.firstSeq[ev.TaskID] = ev.Seq
			}
			if l.frame {
				f.frameBytes[ev.TaskID] += len(l.data)
				touched[ev.TaskID] = true
			}
		}
	}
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

// replaced is lines without the output of call, which newer output or the
// call's end makes superfluous.
func replaced(lines []logLine, call string) []logLine {
	return slices.DeleteFunc(lines, func(l logLine) bool { return l.output && l.call == call })
}

func joined(lines []logLine) []byte {
	var out []byte
	for _, l := range lines {
		out = append(out, l.data...)
	}
	return out
}

// flushLocked writes the pending lines: over the output events that end the
// file, which are written again as far as they still count, else at its end.
// When it fails the file is as it was, or cut says how much of it counts.
// Hold f.mu.
func (f *sessionLog) flushLocked() error {
	if len(f.pending) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(f.path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer file.Close() // a second Close after a write is harmless
	if f.cut >= 0 {
		if err := file.Truncate(f.cut); err != nil {
			return err
		}
		f.cut = -1
	}
	fi, err := file.Stat()
	if err != nil {
		return err
	}
	base, end := f.outputsAt, fi.Size()
	if len(f.outputs) == 0 || end != f.size {
		f.outputs, base = nil, end
	}
	old, outputs := joined(f.outputs), slices.Clone(f.outputs)
	var buf []byte // the file's content from base on
	// A line cut by a crash must not take the next one with it.
	if last := make([]byte, 1); base == end && end > 0 {
		if _, err := file.ReadAt(last, end-1); err == nil && last[0] != '\n' {
			buf = append(buf, '\n')
		}
	}
	for _, l := range f.pending {
		if l.call != "" {
			outputs = replaced(outputs, l.call)
		}
		if l.output {
			outputs = append(outputs, l)
			continue
		}
		buf = append(append(buf, joined(outputs)...), l.data...)
		outputs = nil
	}
	outputsAt := base + int64(len(buf))
	buf = append(buf, joined(outputs)...)

	// What is longer than before goes first: it is what needs room.
	f.places.moved(base)
	n := min(len(buf), len(old))
	if len(buf) > n {
		_, err = f.write(file, buf[n:], end)
	}
	if err == nil && n > 0 {
		_, err = f.write(file, buf[:n], base)
	}
	if err == nil && len(buf) < len(old) {
		err = file.Truncate(base + int64(len(buf)))
	}
	if err != nil {
		var back error
		if n > 0 {
			_, back = f.write(file, old, base)
		}
		if errors.Join(back, file.Truncate(end)) != nil {
			f.pending = append(f.outputs, f.pending...)
			f.outputs, f.cut = nil, base
		}
		return err
	}
	f.pending, f.outputs, f.outputsAt, f.size = nil, outputs, outputsAt, base+int64(len(buf))
	return file.Close() // before a compaction renames over it
}

// maxPending is how much a log keeps before it lets go of the stream frames,
// which only repaint a reply that is in the conversation anyway.
const maxPending = 1 << 20

func (f *sessionLog) boundPendingLocked() {
	n := 0
	for _, l := range f.pending {
		n += len(l.data)
	}
	if n > maxPending {
		f.pending = slices.DeleteFunc(f.pending, func(l logLine) bool { return l.frame })
	}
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
	f.places.moved(0)
	if err := writeFileAtomic(f.path, out, false); err != nil {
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
	if len(f.pending) == 0 {
		return readEventFile(f.path)
	}
	data, err := f.withPendingLocked()
	if err != nil {
		return nil, err
	}
	return readEvents(bytes.NewReader(data))
}

// withPendingLocked is what the file will be once all of it is written.
func (f *sessionLog) withPendingLocked() ([]byte, error) {
	data, err := os.ReadFile(f.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if f.cut >= 0 && f.cut < int64(len(data)) {
		data = data[:f.cut]
	}
	if n := len(data); n > 0 && data[n-1] != '\n' {
		data = append(data, '\n')
	}
	return append(data, joined(f.pending)...), nil
}

// eachLine gives every line of every session's log, one after the other: all of
// them do not fit in memory. A line is only valid during the call.
func (l *SessionLogs) eachLine(f func(session string, line []byte)) error {
	entries, err := os.ReadDir(l.Root)
	if errors.Is(err, fs.ErrNotExist) {
		entries, err = nil, nil
	}
	if err != nil {
		return err
	}
	unwritten := map[string][]byte{} // what the disk has not taken yet
	l.mu.Lock()
	for id, log := range l.files {
		log.mu.Lock()
		if len(log.pending) > 0 {
			unwritten[id], err = log.withPendingLocked()
		}
		log.mu.Unlock()
		if err != nil {
			break
		}
	}
	l.mu.Unlock()
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || unwritten[e.Name()] != nil { // on its way out, or below
			continue
		}
		path, err := l.Path(e.Name())
		if err != nil {
			continue
		}
		file, err := os.Open(path)
		if err != nil {
			if _, serr := os.Stat(path); serr != nil {
				continue
			}
			return err
		}
		err = eventLines(file, func(line []byte) { f(e.Name(), line) })
		file.Close()
		if err != nil {
			return err
		}
	}
	for id, data := range unwritten {
		if err := eventLines(bytes.NewReader(data), func(line []byte) { f(id, line) }); err != nil {
			return err
		}
	}
	return nil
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
		if err := writeFileAtomic(f.path, buf, false); err != nil {
			return err
		}
		f.pending, f.outputs, f.cut = nil, nil, -1
		return nil
	}
	f.pending, f.outputs, f.cut = nil, nil, -1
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
	err := eventLines(f, func(line []byte) {
		var ev core.Event
		if json.Unmarshal(line, &ev) == nil { // else the damaged tail from a crash
			out = append(out, &ev)
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func eventLines(f io.Reader, one func(line []byte)) error {
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		if line := bytes.TrimSpace(sc.Bytes()); len(line) > 0 {
			one(line)
		}
	}
	return sc.Err()
}

func eventLineLen(ev *core.Event) int {
	line, err := json.Marshal(ev)
	if err != nil {
		return 0
	}
	return len(line) + 1
}
