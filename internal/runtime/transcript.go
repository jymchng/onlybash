package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// TranscriptEntry is one record in the model-editable working memory. It
// carries enough metadata to replay a conversation (tool calls and their
// results) without the runtime depending on it for operational state.
type TranscriptEntry struct {
	Role       string           `json:"role"`
	Content    string           `json:"content,omitempty"`
	ToolCalls  []model.ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
	Name       string           `json:"name,omitempty"`
	// Reasoning is kept for providers that need it back (PRD-055). It is
	// shared, never changed in place.
	Reasoning *model.Reasoning `json:"reasoning,omitempty"`
	// Images are what a tool result shows or the person pasted; the data is
	// not here (PRD-073).
	Images    []ImageRef `json:"images,omitempty"`
	Timestamp time.Time  `json:"timestamp"`
	// Model wrote an assistant entry. It is not sent to providers.
	Model string `json:"model,omitempty"`
	// TaskID ties a prompt to the turn it started, and so to that turn's
	// file snapshots (PRD-059). It is not sent to providers.
	TaskID string `json:"task_id,omitempty"`
	// Notice is a line a person sees before the entry: another model
	// answered. It is not sent to providers.
	Notice string `json:"notice,omitempty"`
	// Stopped says that the turn was stopped after this entry. It is not sent
	// to providers.
	Stopped bool `json:"stopped,omitempty"`
	// Shown is what a person sees of a user entry with more in its Content.
	// Read it with skills.ShownOf.
	Shown *core.Shown `json:"shown,omitempty"`
	// Instructions are the instruction files that a tool result brought, by
	// their real paths.
	Instructions []string `json:"instructions,omitempty"`
	// Changes are the files that a command changed, for the person. They are
	// not sent to providers.
	Changes *FileChanges `json:"changes,omitempty"`
	// Style marks the entry that told the model of another output style.
	Style string `json:"style,omitempty"`
	// Carried says where a summary has the parts that stay after it word for
	// word (compact_carry.go).
	Carried []CarriedPart `json:"carried,omitempty"`
	// Loaded says where a prompt has the instructions of skills.
	Loaded []CarriedPart `json:"loaded,omitempty"`
	// MentionBytes is how much at the end of Content was added for mentioned
	// files, CommandBytes how much at its start names a command. Only read:
	// entries written before there was Shown may have them.
	MentionBytes *int `json:"mention_bytes,omitempty"`
	CommandBytes *int `json:"command_bytes,omitempty"`
}

// transcriptFile is the on-disk envelope. A bare JSON array is also accepted
// when loading, because the model may rewrite the file by hand.
type transcriptFile struct {
	Version int               `json:"version"`
	Entries []TranscriptEntry `json:"entries"`
}

const transcriptVersion = 1

// Transcript is a JSON-backed, concurrency-safe working-memory log. The model
// may append to it, replace it or prune it; the runtime never rebuilds
// operational state from it.
type Transcript struct {
	mu      sync.Mutex
	path    string
	entries []TranscriptEntry
	// entryJSON caches each entry's indented JSON encoding at the exact
	// position it takes inside transcriptFile ("    " prefix, two-space
	// indent), so Size() is O(1) and Save() never re-marshals unchanged
	// entries. entryBytes mirrors len(entryJSON[i]) and messageBytes is the
	// context-accounting size (content + tool-call JSON) of all entries.
	entryJSON    [][]byte
	entryBytes   int
	messageBytes int
	size         int // encoded transcriptFile bytes; valid when sized
	sized        bool
	// version is bumped after every mutation (Append, Replace, Prune). The
	// async writer records the version it wrote so a save with nothing new
	// is a no-op, and a burst of saves rebuilds the payload at most once.
	version atomic.Uint64

	// Asynchronous coalescing writer for non-critical saves (PRD-004/031).
	// SaveAsync only records the newest version; the writer encodes it.
	saveQ          sync.Mutex
	saveCond       *sync.Cond
	pendingVersion uint64
	hasPending     bool
	saving         bool
	saveErr        error
	writtenVersion uint64     // guarded by saveQ: version last put on disk
	writeMu        sync.Mutex // serialises writes for this transcript

	unsaved *Unsaved // takes what cannot be written; may be nil
	mended  bool     // the file was damaged when it was loaded

	// Other turns of the same conversation (transcript_shared.go), guarded
	// by mu.
	onDisk os.FileInfo     // the file as last read or written here
	kept   []byte          // or what unsaved had, when it was ahead of the file
	own    map[string]bool // tasks whose prompt was appended here
	known  map[string]bool // tasks in the file when it was loaded
	others []turnPart      // what other turns wrote since
}

// NewTranscript returns a transcript backed by path. An empty path keeps the
// transcript in memory only. Call Load to restore an existing file.
func NewTranscript(path string) *Transcript {
	return &Transcript{path: path}
}

// Path returns the backing file path (may be empty).
func (t *Transcript) Path() string { return t.path }

// Load reads the transcript from disk. A missing file leaves the transcript
// empty. A corrupt file is preserved as "<path>.bak" and the transcript starts
// with what could be read of it, so a bad edit by the model cannot wedge the next
// run.
func (t *Transcript) Load() error {
	if t.path == "" {
		return nil
	}
	defer lockTranscript(t.path)() // before mu, as when it is written
	t.mu.Lock()
	defer t.mu.Unlock()
	kept, ok := t.unsaved.Get(t.path)
	info, _ := os.Stat(t.path)
	if ok {
		info = nil // the file is behind
	}
	defer func() { t.loadedLocked(info, kept) }()
	data, err := kept, error(nil)
	if !ok {
		data, err = disk.ReadFile(t.path)
	}
	if errors.Is(err, os.ErrNotExist) {
		t.resetCacheLocked(nil)
		return nil
	}
	if err != nil {
		return errs.Errorf("read transcript: %w", err)
	}
	entries, err := decodeTranscript(data)
	if err != nil {
		// Keep the damaged file for inspection and start clean.
		if disk.Replace(t.path+".bak", data, 0o600) != nil {
			_ = disk.Rename(t.path, t.path+".bak") // needs no room
		}
		if json.Valid(data) { // written by hand in another form
			t.resetCacheLocked(nil)
			return nil
		}
		entries = disk.Salvage[TranscriptEntry](data, "entries")
		if t.unsaved != nil && t.unsaved.Rebuild != nil {
			entries = t.unsaved.Rebuild(t.path, entries)
		}
		t.mended = true
		t.resetCacheLocked(entries)
		return nil
	}
	if enc := splitEntries(data, len(entries)); enc != nil {
		t.setEntriesLocked(entries, enc)
		return nil
	}
	t.resetCacheLocked(entries)
	return nil
}

func decodeTranscript(data []byte) ([]TranscriptEntry, error) {
	var file transcriptFile
	if err := json.Unmarshal(data, &file); err == nil && file.Entries != nil {
		return file.Entries, nil
	}
	var arr []TranscriptEntry
	if err := json.Unmarshal(data, &arr); err != nil {
		return nil, err
	}
	return arr, nil
}

// splitEntries cuts a transcript file the runtime wrote into its n encoded
// entries, so that loading a long conversation does not encode it again. data
// must be valid JSON. It returns nil for a file in another layout (one the
// model wrote by hand), which is then encoded entry by entry.
func splitEntries(data []byte, n int) [][]byte {
	const start = "    {\n      \"role\": \""
	body, ok := bytes.CutPrefix(data, []byte(transcriptHead+transcriptOpen))
	if !ok || n == 0 {
		return nil
	}
	if body, ok = bytes.CutSuffix(body, []byte(transcriptClose)); !ok {
		return nil
	}
	// A JSON string holds no raw line break, and what is nested in an entry
	// is indented deeper, so only the end of an entry matches.
	enc := bytes.Split(body, []byte("\n    }"+transcriptComma))
	if len(enc) != n {
		return nil
	}
	at := 0
	for i, e := range enc {
		if !bytes.HasPrefix(e, []byte(start)) {
			return nil
		}
		end := at + len(e)
		if i < n-1 {
			end += len("\n    }")
		}
		enc[i] = body[at:end:end]
		at = end + len(transcriptComma)
	}
	return enc
}

// Append adds an entry. A zero timestamp is stamped with the current UTC time.
// Append does not write to disk; call Save (or Replace) when persistence is
// wanted.
func (t *Transcript) Append(e TranscriptEntry) {
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}
	if e.Role == model.RoleUser && e.Shown == nil && e.MentionBytes == nil && e.CommandBytes == nil && skills.LooksMarked(e.Content) {
		e.Shown = &core.Shown{Text: e.Content} // a person wrote the marks
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	e = cloneEntry(e)
	t.entries = append(t.entries, e)
	if e.TaskID != "" {
		if t.own == nil {
			t.own = map[string]bool{}
		}
		t.own[e.TaskID] = true
	}
	enc := encodeEntry(e)
	t.entryJSON = append(t.entryJSON, enc)
	t.entryBytes += len(enc)
	t.messageBytes += encodeMessageBytes(e)
	t.sized = false
	t.version.Add(1)
}

// markStopped notes on the newest entry that the turn was stopped there. A
// turn stopped before its prompt was recorded leaves nothing.
func (t *Transcript) markStopped() {
	t.mu.Lock()
	began := len(t.own) > 0
	t.mu.Unlock()
	if began {
		t.StopLast()
	}
}

// StopLast notes on the newest entry, whoever wrote it, that its turn was
// stopped there.
func (t *Transcript) StopLast() {
	t.mu.Lock()
	defer t.mu.Unlock()
	i := len(t.entries) - 1
	if i < 0 || t.entries[i].Stopped {
		return
	}
	t.entries[i].Stopped = true
	t.reencodeLocked(i)
}

// reencodeLocked notes that entry i is another than it was. Hold t.mu.
func (t *Transcript) reencodeLocked(i int) {
	enc := encodeEntry(t.entries[i])
	t.entryBytes += len(enc) - len(t.entryJSON[i])
	t.entryJSON[i] = enc
	t.sized = false
	t.version.Add(1)
}

// Entries returns a copy of every entry.
func (t *Transcript) Entries() []TranscriptEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]TranscriptEntry, len(t.entries))
	for i, e := range t.entries {
		out[i] = cloneEntry(e)
	}
	return out
}

// Len reports the number of entries.
func (t *Transcript) Len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}

// ModelMessages converts the transcript to model messages without cloning
// entries. Providers must treat the returned slices as read-only; the message
// content strings are immutable and ToolCalls slices are shared with entries.
func (t *Transcript) ModelMessages() []model.Message {
	t.mu.Lock()
	defer t.mu.Unlock()
	msgs := make([]model.Message, 0, len(t.entries))
	for _, e := range t.entries {
		msgs = append(msgs, model.Message{
			Role:       e.Role,
			Content:    e.Content,
			ToolCalls:  e.ToolCalls,
			ToolCallID: e.ToolCallID,
			Name:       e.Name,
			Reasoning:  e.Reasoning,
		})
	}
	return msgs
}

// Replace swaps the whole working memory for entries (model rewrite) and
// persists the result.
func (t *Transcript) Replace(entries []TranscriptEntry) error {
	t.mu.Lock()
	cloned := make([]TranscriptEntry, len(entries))
	for i, e := range entries {
		if e.Timestamp.IsZero() {
			e.Timestamp = time.Now().UTC()
		}
		cloned[i] = cloneEntry(e)
	}
	t.resetCacheLocked(cloned)
	t.version.Add(1)
	payload, v, err := t.payloadVersionLocked()
	t.mu.Unlock()
	if err != nil {
		return err
	}
	return t.writeVersioned(payload, v)
}

// Save writes the transcript atomically: encode to a temporary file in the
// same directory, fsync it, then rename it over the target. It is the
// durability barrier for the asynchronous writer: it waits for a pending
// background write and returns its error.
func (t *Transcript) Save() error {
	if err := t.waitSaves(); err != nil {
		return err
	}
	// Hold writeMu across the encode and the write so a concurrent async
	// writer cannot put a newer payload on disk before this one.
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	t.mu.Lock()
	payload, v, err := t.payloadVersionLocked()
	t.mu.Unlock()
	if err != nil {
		return err
	}
	if err := t.writePayload(payload); err != nil {
		return err
	}
	t.recordWritten(v)
	return nil
}

// saveIfChanged is Save, except that it leaves the file alone when the newest
// state is already on disk.
func (t *Transcript) saveIfChanged() error {
	t.SaveAsync()
	return t.waitSaves()
}

// SaveAsync schedules a background write of the newest transcript state. It
// does not encode the transcript: it records the current version, so a burst
// of calls collapses into at most one payload rebuild by the writer. Call
// Save at a durability point; it waits for any pending async write and
// returns its error.
func (t *Transcript) SaveAsync() {
	if t.path == "" {
		return
	}
	t.saveQ.Lock()
	if t.saveCond == nil {
		t.saveCond = sync.NewCond(&t.saveQ)
	}
	t.pendingVersion = t.version.Load()
	t.hasPending = true
	if !t.saving {
		t.saving = true
		go t.drainSaves()
	}
	t.saveQ.Unlock()
}

// drainSaves writes the newest state for each burst of SaveAsync calls. It
// rebuilds the payload after a write only when another save arrived while it
// was writing, so a burst of 100 calls during one write costs one rebuild.
func (t *Transcript) drainSaves() {
	for {
		t.saveQ.Lock()
		if !t.hasPending {
			t.saving = false
			t.saveCond.Broadcast()
			t.saveQ.Unlock()
			return
		}
		want := t.pendingVersion
		t.hasPending = false
		written := t.writtenVersion
		t.saveQ.Unlock()
		if want <= written {
			// Nothing changed since the last write: this save is a no-op.
			continue
		}
		if err := t.saveNewest(); err != nil {
			t.saveQ.Lock()
			t.saveErr = err
			t.saving = false
			t.saveCond.Broadcast()
			t.saveQ.Unlock()
			return
		}
	}
}

// saveNewest encodes the current transcript under mu and writes it unless a
// newer version is already on disk.
func (t *Transcript) saveNewest() error {
	t.mu.Lock()
	payload, v, err := t.payloadVersionLocked()
	t.mu.Unlock()
	if err != nil {
		return err
	}
	return t.writeVersioned(payload, v)
}

// payloadVersionLocked encodes the transcript and reports the version it
// encodes. mu must be held: every mutation bumps version under mu, so the
// payload and the version always describe the same entries.
//
//go:noinline
func (t *Transcript) payloadVersionLocked() ([]byte, uint64, error) {
	payload, err := t.payloadLocked()
	return payload, t.version.Load(), err
}

// writeVersioned writes payload for version v unless that version, or a
// newer one, is already on disk. writeMu orders the writes, so a slow writer
// can never replace a newer file with an older payload.
func (t *Transcript) writeVersioned(payload []byte, v uint64) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	t.saveQ.Lock()
	if v <= t.writtenVersion {
		t.saveQ.Unlock()
		return nil
	}
	t.saveQ.Unlock()
	if err := t.writePayload(payload); err != nil {
		return err
	}
	t.recordWritten(v)
	return nil
}

// recordWritten notes that version v (or newer) is on disk.
func (t *Transcript) recordWritten(v uint64) {
	t.saveQ.Lock()
	if v > t.writtenVersion {
		t.writtenVersion = v
	}
	t.saveQ.Unlock()
}

// waitSaves waits for the background writer to finish draining and returns
// any error it recorded, clearing it.
func (t *Transcript) waitSaves() error {
	t.saveQ.Lock()
	if t.saveCond == nil {
		t.saveCond = sync.NewCond(&t.saveQ)
	}
	for t.saving {
		t.saveCond.Wait()
	}
	err := t.saveErr
	t.saveErr = nil
	t.saveQ.Unlock()
	return err
}

// resetCacheLocked rebuilds the encoded-entry cache for a new entry slice.
func (t *Transcript) resetCacheLocked(entries []TranscriptEntry) {
	enc := make([][]byte, len(entries))
	for i, e := range entries {
		enc[i] = encodeEntry(e)
	}
	t.setEntriesLocked(entries, enc)
}

// setEntriesLocked replaces the entries; enc is the encoding of each.
func (t *Transcript) setEntriesLocked(entries []TranscriptEntry, enc [][]byte) {
	t.entries = entries
	t.entryJSON = enc
	t.entryBytes = 0
	t.messageBytes = 0
	for i, e := range entries {
		t.entryBytes += len(enc[i])
		t.messageBytes += encodeMessageBytes(e)
	}
	t.sized = false
}

// encodeEntry renders one entry exactly as json.MarshalIndent would inside
// the transcriptFile envelope: the array element prefix is four spaces and
// the inner indent is two spaces.
func encodeEntry(e TranscriptEntry) []byte {
	b, err := json.MarshalIndent(e, "    ", "  ")
	if err != nil {
		// Entry fields are strings, slices and a time.Time; MarshalIndent
		// cannot fail on them. Keep the fallback for safety.
		return []byte("    {}")
	}
	// MarshalIndent does not prefix its first line; inside the array the
	// element line carries the four-space array indent.
	out := make([]byte, 0, len(b)+4)
	out = append(out, "    "...)
	out = append(out, b...)
	return out
}

// encodeMessageBytes is the context-accounting size of the model message an
// entry becomes: its content plus the JSON encoding of every tool call and
// the reasoning kept with it.
func encodeMessageBytes(e TranscriptEntry) int {
	n := len(e.Content) + e.Reasoning.Size()
	for _, c := range e.ToolCalls {
		b, err := json.Marshal(c)
		if err == nil {
			n += len(b)
		}
	}
	return n
}

// writePayload writes payload to the transcript's path. Callers serialise
// writes with writeMu; a temp file is written, fsynced and renamed atomically.
func (t *Transcript) writePayload(payload []byte) error {
	t.mu.Lock()
	path := t.path
	t.mu.Unlock()
	if path == "" {
		return nil
	}
	failed, err := t.writeShared(path, payload)
	if failed != nil && t.unsaved.Report != nil {
		t.unsaved.Report(failed)
	}
	return err
}

// writeShared writes payload with what other turns wrote since. failed says
// why the result is in unsaved and not in the file.
func (t *Transcript) writeShared(path string, payload []byte) (failed, err error) {
	defer lockTranscript(path)()
	payload, err = t.sharedPayload(path, payload)
	if err != nil {
		return nil, err
	}
	if failed, err = t.unsaved.write(path, payload); err != nil {
		return nil, err
	}
	var info os.FileInfo
	if failed == nil {
		info, _ = os.Stat(path)
		payload = nil
	}
	t.mu.Lock()
	t.onDisk, t.kept = info, payload
	t.mu.Unlock()
	return failed, nil
}

// transcriptWrites counts writeTranscriptFile calls. Tests use it to prove a
// no-op save does not touch the disk; tests that read it must not run in
// parallel with each other.
var transcriptWrites atomic.Int64

func writeTranscriptFile(path string, payload []byte) error {
	if path == "" {
		return nil
	}
	transcriptWrites.Add(1)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errs.Errorf("create transcript dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".transcript-*.tmp")
	if err != nil {
		return errs.Errorf("create transcript temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(payload); err != nil {
		cleanup()
		return errs.Errorf("write transcript: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return errs.Errorf("sync transcript: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return errs.Errorf("close transcript: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		_ = os.Remove(tmpName)
		return errs.Errorf("chmod transcript: %w", err)
	}
	if err := disk.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return errs.Errorf("rename transcript: %w", err)
	}
	return nil
}

// encoded transcriptFile envelope bytes, split around the entry array.
const (
	transcriptHead  = "{\n  \"version\": 1,\n  \"entries\": "
	transcriptNull  = "null\n}"
	transcriptEmpty = "[]\n}"
	transcriptOpen  = "[\n"
	transcriptClose = "\n  ]\n}"
	transcriptComma = ",\n"
)

// payloadLocked renders the encoded transcript from cached entry JSON. The
// bytes are identical to json.MarshalIndent(transcriptFile{1, entries},"","  ").
func (t *Transcript) payloadLocked() ([]byte, error) {
	if t.entries == nil {
		b := make([]byte, 0, len(transcriptHead)+len(transcriptNull))
		b = append(b, transcriptHead...)
		b = append(b, transcriptNull...)
		return b, nil
	}
	if len(t.entries) == 0 {
		b := make([]byte, 0, len(transcriptHead)+len(transcriptEmpty))
		b = append(b, transcriptHead...)
		b = append(b, transcriptEmpty...)
		return b, nil
	}
	n := len(transcriptHead) + len(transcriptOpen) + t.entryBytes +
		len(transcriptComma)*(len(t.entries)-1) + len(transcriptClose)
	b := bytes.NewBuffer(make([]byte, 0, n))
	b.WriteString(transcriptHead)
	b.WriteString(transcriptOpen)
	for i, enc := range t.entryJSON {
		if i > 0 {
			b.WriteString(transcriptComma)
		}
		b.Write(enc)
	}
	b.WriteString(transcriptClose)
	return b.Bytes(), nil
}

// Size reports the encoded size of the transcript in bytes. It is O(1) after
// the first call: each entry's encoded size is cached when appended.
func (t *Transcript) Size() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.sized {
		t.size = t.computeSizeLocked()
		t.sized = true
	}
	return t.size
}

func (t *Transcript) computeSizeLocked() int {
	if t.entries == nil {
		return len(transcriptHead) + len(transcriptNull)
	}
	if len(t.entries) == 0 {
		return len(transcriptHead) + len(transcriptEmpty)
	}
	return len(transcriptHead) + len(transcriptOpen) + t.entryBytes +
		len(transcriptComma)*(len(t.entries)-1) + len(transcriptClose)
}

// MessageBytes is the cached context-accounting size (content, tool-call
// JSON and reasoning) of all entries.
func (t *Transcript) MessageBytes() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.messageBytes
}

// Prune drops the oldest entries until the encoded transcript fits within
// maxBytes. If a single entry is still too large, its content is cut to the
// longest prefix that fits.
func (t *Transcript) Prune(maxBytes int) error {
	if maxBytes <= 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.entries) == 0 {
		return nil
	}
	if !t.sized {
		t.size = t.computeSizeLocked()
		t.sized = true
	}
	// Drop oldest entries while the encoded size stays above the bound.
	// Each removal subtracts the cached encoded entry and separator; no
	// entry is re-marshalled.
	changed := false
	for len(t.entries) > 1 && t.size > maxBytes {
		if len(t.entries) > 1 {
			t.size -= len(t.entryJSON[0]) + len(transcriptComma)
		} else {
			t.size -= len(t.entryJSON[0])
		}
		t.entryBytes -= len(t.entryJSON[0])
		t.messageBytes -= encodeMessageBytes(t.entries[0])
		t.entries = t.entries[1:]
		t.entryJSON = t.entryJSON[1:]
		changed = true
	}
	if changed {
		t.version.Add(1)
	}
	if t.size <= maxBytes {
		return nil
	}
	// One entry remains and is too large. Find the byte prefix that fits by
	// encoding only that entry at each binary-search step.
	last := &t.entries[len(t.entries)-1]
	if last.Reasoning != nil {
		// Reasoning goes before content: it is no use without the whole
		// reply it belongs to.
		t.messageBytes -= last.Reasoning.Size()
		last.Reasoning = nil
		t.version.Add(1)
	}
	if last.Shown != nil {
		last.Shown = nil
		t.version.Add(1)
	}
	base := len(transcriptHead) + len(transcriptOpen) + len(transcriptClose)
	// The encoded size with this entry's content is base + len(encoded).
	// Cached entryBytes includes the old encoding; recompute from the entry.
	encodeLast := func() []byte {
		enc := encodeEntry(*last)
		return enc
	}
	oldLen := len(t.entryJSON[len(t.entryJSON)-1])
	oldContent := last.Content
	lo, hi := 0, len(oldContent)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		last.Content = truncateBytes(oldContent, mid)
		enc := encodeLast()
		if base+len(enc) <= maxBytes {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	last.Content = truncateBytes(oldContent, lo)
	enc := encodeLast()
	t.entryJSON[len(t.entryJSON)-1] = enc
	t.entryBytes += len(enc) - oldLen
	t.messageBytes += len(last.Content) - len(oldContent)
	t.size = base + len(enc)
	t.sized = true
	if lo != len(oldContent) {
		t.version.Add(1)
	}
	return nil
}

// truncateBytes returns at most n bytes of s without splitting a UTF-8 rune.
//
//go:noinline
func truncateBytes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

func cloneEntry(e TranscriptEntry) TranscriptEntry {
	if e.ToolCalls != nil {
		calls := make([]model.ToolCall, len(e.ToolCalls))
		copy(calls, e.ToolCalls)
		e.ToolCalls = calls
	}
	return e
}

// entryStamp returns entry i's timestamp and role, for matching data kept
// beside the transcript (turn context, PRD-044) to the entry it belongs to.
func (t *Transcript) entryStamp(i int) (time.Time, string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if i < 0 || i >= len(t.entries) {
		return time.Time{}, "", false
	}
	return t.entries[i].Timestamp, t.entries[i].Role, true
}
