package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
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

// taskEvents is Load for one task: with what a full disk has not taken yet.
func (l *SessionLogs) taskEvents(sessionID, taskID string) ([]*core.Event, error) {
	f, err := l.log(sessionID)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	if len(f.pending) == 0 {
		f.mu.Unlock()
		return readTaskEvents(f.path, taskID)
	}
	defer f.mu.Unlock()
	events, err := f.eventsLocked()
	return slices.DeleteFunc(events, func(e *core.Event) bool { return e.TaskID != taskID }), err
}

// readTaskEvents is readEventFile for one task: the other lines are not
// decoded.
func readTaskEvents(path, taskID string) ([]*core.Event, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	id, err := json.Marshal(taskID)
	if err != nil {
		return nil, err
	}
	var out []*core.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		if !bytes.Contains(sc.Bytes(), id) {
			continue
		}
		var ev core.Event
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.TaskID == taskID {
			out = append(out, &ev)
		}
	}
	return out, sc.Err()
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
