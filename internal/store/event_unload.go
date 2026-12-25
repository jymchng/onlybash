package store

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"sort"

	"github.com/jymchng/onlybash/internal/core"
)

// unloadFinishedLocked drops the events of finished tasks from memory: the
// session logs hold them, and ListEvents reads them there. Without it the
// daemon keeps every command's output of every conversation (card #236).
// The events pruned from the live window go too. Hold mu.
func (m *Memory) unloadFinishedLocked() {
	if m.logs == nil {
		return
	}
	gone := map[string]bool{}
	for id := range m.eventsByTask {
		if t := m.tasks[id]; t != nil && t.State.Terminal() && !m.unlogged[id] {
			gone[id] = true
		}
	}
	if len(gone) == 0 && len(m.pruned) == 0 {
		return
	}
	var kept []*core.Event
	for _, e := range m.events {
		if gone[e.TaskID] {
			logs := m.unloaded[e.TaskID]
			if log := m.sessionOfLocked(e); !slices.Contains(logs, log) {
				logs = append(logs, log)
			}
			// Written before its task had a session, it is in the shared log.
			if e.SessionID == "" && !slices.Contains(logs, unassignedLog) {
				logs = append(logs, unassignedLog)
			}
			m.unloaded[e.TaskID] = logs
		} else if !m.pruned[e.ID] {
			kept = append(kept, e)
		}
	}
	m.events = kept
	m.pruned = make(map[string]bool)
	for id := range gone {
		delete(m.eventsByTask, id)
		delete(m.streamBytes, id)
	}
}

// loggedEvents reads a task's events after afterSeq from its session logs,
// ordered by Seq, and the oldest sequence they still hold.
func (m *Memory) loggedEvents(taskID string, logs []string, afterSeq int64) (events []*core.Event, first int64, err error) {
	for _, log := range logs {
		all, err := m.logs.taskEvents(log, taskID)
		if err != nil {
			return nil, 0, err
		}
		events = append(events, all...)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Seq < events[j].Seq })
	if len(events) > 0 {
		first = events[0].Seq
	}
	// The commands of a finished task have ended: none of their live output
	// comes back (card #136), also from a log that holds some.
	events = slices.DeleteFunc(events, isOutputEvent)
	i := sort.Search(len(events), func(i int) bool { return events[i].Seq > afterSeq })
	return events[i:], first, nil
}

// LoggedEvents implements LoggedEventStore. Nothing of an event is decoded
// but what says whether it belongs in the answer.
func (m *Memory) LoggedEvents(ctx context.Context, taskID string, afterSeq int64, limit int) (_ [][]byte, ok bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	m.mu.RLock()
	logs := slices.Clone(m.unloaded[taskID])
	m.mu.RUnlock()
	type event struct {
		TaskID string `json:"task_id"`
		Seq    int64  `json:"seq"`
		Type   string `json:"type"`
		line   []byte
	}
	var events []event
	for _, log := range logs {
		f, err := m.logs.log(log)
		if err != nil {
			return nil, false, err
		}
		f.mu.Lock()
		if len(f.pending) > 0 {
			f.mu.Unlock()
			return nil, false, nil
		}
		lines, err := f.places.read(f.path, taskID)
		f.mu.Unlock()
		if err != nil {
			return nil, false, err
		}
		for _, line := range lines {
			ev := event{line: bytes.TrimSpace(line)}
			if json.Unmarshal(line, &ev) == nil && ev.TaskID == taskID {
				events = append(events, ev)
			}
		}
	}
	slices.SortStableFunc(events, func(a, b event) int { return cmp.Compare(a.Seq, b.Seq) })
	if len(events) == 0 || events[0].Seq > 1 && afterSeq < events[0].Seq {
		return nil, false, nil // ListEvents says that older ones are gone
	}
	out := make([][]byte, 0, len(events))
	for _, ev := range events {
		if ev.Type != "tool.output" && ev.Seq > afterSeq && (limit <= 0 || len(out) < limit) {
			out = append(out, ev.line)
		}
	}
	return out, true, nil
}

// taskEvents is Load for one task: with what a full disk has not taken yet.
func (l *SessionLogs) taskEvents(sessionID, taskID string) ([]*core.Event, error) {
	f, err := l.log(sessionID)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.pending) == 0 {
		lines, err := f.places.read(f.path, taskID)
		var out []*core.Event
		for _, line := range lines {
			var ev core.Event
			if json.Unmarshal(line, &ev) == nil && ev.TaskID == taskID {
				out = append(out, &ev)
			}
		}
		return out, err
	}
	events, err := f.eventsLocked()
	return slices.DeleteFunc(events, func(e *core.Event) bool { return e.TaskID != taskID }), err
}

// taskPlaces is where in a log the events of each task are. Whoever opens a
// conversation asks for one task after the other, and each would read the
// whole log (card speed). It grows with the log and starts again when the
// file is another one or bytes it knows were written over.
type taskPlaces struct {
	at    map[string][2]int64 // from the first line to the end of the last
	upTo  int64
	file  fs.FileInfo
	bytes int64 // read so far; tests look
}

// moved says that the log was written from here on.
func (p *taskPlaces) moved(from int64) {
	if from < p.upTo {
		*p = taskPlaces{bytes: p.bytes}
	}
}

var taskIDField = []byte(`"task_id":"`)

// read returns the lines of a log that name the task; one may be another's.
func (p *taskPlaces) read(path, taskID string) ([][]byte, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if p.at == nil || fi.Size() < p.upTo || !os.SameFile(fi, p.file) {
		*p = taskPlaces{at: map[string][2]int64{}, bytes: p.bytes}
	}
	p.file = fi
	if fi.Size() > p.upTo {
		if err := p.scan(io.NewSectionReader(f, p.upTo, fi.Size()-p.upTo)); err != nil {
			return nil, err
		}
	}
	id, err := json.Marshal(taskID)
	if err != nil {
		return nil, err
	}
	at, ok := p.at[string(id[1:len(id)-1])]
	if !ok {
		return nil, nil
	}
	data := make([]byte, at[1]-at[0])
	n, err := f.ReadAt(data, at[0])
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	p.bytes += int64(n)
	var out [][]byte
	for line := range bytes.Lines(data[:n]) {
		if bytes.Contains(line, id) {
			out = append(out, line)
		}
	}
	return out, nil
}

// scan notes the lines of r, the log from upTo on. A last line without its
// end is noted and read again the next time: a crash may have cut it.
func (p *taskPlaces) scan(r io.Reader) error {
	in := bufio.NewReaderSize(r, 64<<10)
	var line []byte
	for {
		part, err := in.ReadSlice('\n')
		p.bytes += int64(len(part))
		if errors.Is(err, bufio.ErrBufferFull) {
			line = append(line, part...)
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if len(line) > 0 {
			line = append(line, part...)
			part = line
		}
		// Every place that looks like the field counts: read decides.
		end := p.upTo + int64(len(part))
		for rest := part; ; {
			_, after, ok := bytes.Cut(rest, taskIDField)
			if !ok {
				break
			}
			id, next, _ := bytes.Cut(after, []byte{'"'})
			at, seen := p.at[string(id)]
			if !seen {
				at[0] = p.upTo
			}
			at[1] = end
			p.at[string(id)] = at
			rest = next
		}
		if err != nil {
			return nil
		}
		p.upTo, line = end, line[:0]
	}
}

// pageEvents puts the gap notice, if the cursor is below the oldest retained
// event, before up to limit of the events after it.
func pageEvents(taskID string, after []*core.Event, afterSeq, first int64, limit int) []*core.Event {
	if limit > 0 && len(after) > limit {
		after = after[:limit]
	}
	out := make([]*core.Event, 0, len(after)+1)
	if len(after) > 0 && first > 1 && afterSeq < first {
		out = append(out, gapEvent(taskID, afterSeq, first))
	}
	return append(out, after...)
}
