package runtime

// Two turns of one conversation can run at the same time: two terminals have
// it open, or a turn waits for an answer while another prompt runs. Each has
// its own Transcript of the same file and writes it whole, so what the other
// wrote is put back before every write.

import (
	"os"
	"sync"
)

// transcriptLocks serialises read, merge and write of one file among the
// transcripts of this process. Entries stay: they are as many as the sessions
// this process ran.
var transcriptLocks sync.Map // path -> *sync.Mutex

func lockTranscript(path string) func() {
	l, _ := transcriptLocks.LoadOrStore(path, new(sync.Mutex))
	mu := l.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// turnPart is what one turn wrote: its prompt, which carries the task id, and
// every entry up to the next prompt.
type turnPart struct {
	taskID  string // "" for entries before the first prompt with an id
	entries []TranscriptEntry
}

func turnParts(entries []TranscriptEntry) []turnPart {
	var out []turnPart
	start := 0
	for i := 1; i <= len(entries); i++ {
		if i == len(entries) || entries[i].TaskID != "" {
			out = append(out, turnPart{taskID: entries[start].TaskID, entries: entries[start:i:i]})
			start = i
		}
	}
	return out
}

// loadedLocked notes the file, or the unsaved state, t.entries came from.
func (t *Transcript) loadedLocked(info os.FileInfo, kept []byte) {
	t.onDisk, t.kept = info, kept
	t.others = nil
	t.own = map[string]bool{}
	t.known = map[string]bool{}
	for _, e := range t.entries {
		if e.TaskID != "" {
			t.known[e.TaskID] = true
		}
	}
}

// sharedPayload is payload, or, when another turn wrote the file since this
// transcript last read or wrote it, the entries of both. The file's lock is
// held.
func (t *Transcript) sharedPayload(path string, payload []byte) ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if data := t.changedLocked(path); data != nil && t.known != nil {
		if entries, err := decodeTranscript(data); err == nil {
			t.noteOthersLocked(entries)
		}
	}
	if len(t.others) == 0 {
		return payload, nil
	}
	both := &Transcript{}
	both.resetCacheLocked(t.withOthersLocked())
	return both.payloadLocked()
}

// changedLocked is the conversation as it was last written, by any turn, when
// that is not what this transcript read or wrote last; nil otherwise. What
// could not be saved is newer than the file.
func (t *Transcript) changedLocked(path string) []byte {
	if kept, ok := t.unsaved.Get(path); ok {
		if len(kept) > 0 && len(t.kept) > 0 && &kept[0] == &t.kept[0] {
			return nil
		}
		return kept
	}
	info, err := os.Stat(path)
	if err != nil || t.onDisk != nil && sameFile(info, t.onDisk) {
		return nil
	}
	data, _ := os.ReadFile(path)
	return data
}

// sameFile: every write renames a new file into place.
func sameFile(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// noteOthersLocked keeps the turns in entries, the file's, that this
// transcript did not write itself.
func (t *Transcript) noteOthersLocked(entries []TranscriptEntry) {
	held := map[string]bool{}
	for _, e := range t.entries {
		held[e.TaskID] = true
	}
	t.others = nil
	for _, p := range turnParts(entries) {
		// A turn read at the start and gone since was summarised or removed
		// here on purpose.
		if p.taskID == "" || t.own[p.taskID] || t.known[p.taskID] && !held[p.taskID] {
			continue
		}
		t.others = append(t.others, p)
	}
}

// withOthersLocked is the conversation with the other turns' own version of
// what they wrote. A turn this transcript does not have goes in by the time
// of its prompt.
func (t *Transcript) withOthersLocked() []TranscriptEntry {
	parts := turnParts(t.entries)
	for _, o := range t.others {
		at := len(parts)
		found := false
		for i, p := range parts {
			if p.taskID == o.taskID {
				parts[i], found = o, true
				break
			}
			if at == len(parts) && t.own[p.taskID] && p.entries[0].Timestamp.After(o.entries[0].Timestamp) {
				at = i
			}
		}
		if !found {
			parts = append(parts[:at:at], append([]turnPart{o}, parts[at:]...)...)
		}
	}
	var out []TranscriptEntry
	for _, p := range parts {
		out = append(out, p.entries...)
	}
	return out
}
