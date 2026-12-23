package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// TestTranscriptSizeMatchesMarshal verifies the cached size and payload equal
// the full json.MarshalIndent encoding after appends, replacement and pruning.
func TestTranscriptSizeMatchesMarshal(t *testing.T) {
	t.Parallel()
	tr := NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
	wantSize := func() int {
		b, err := json.MarshalIndent(transcriptFile{Version: transcriptVersion, Entries: tr.entries}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		return len(b)
	}
	if got, want := tr.Size(), wantSize(); got != want {
		t.Fatalf("empty size = %d, want %d", got, want)
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tr.Append(TranscriptEntry{Role: model.RoleUser, Content: "hi\n\"there\"", Timestamp: now})
	tr.Append(TranscriptEntry{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"ls"}`}}, Timestamp: now.Add(time.Second)})
	tr.Append(TranscriptEntry{Role: model.RoleTool, Content: "out", ToolCallID: "c1", Name: "bash", Timestamp: now.Add(2 * time.Second)})
	if got, want := tr.Size(), wantSize(); got != want {
		t.Fatalf("size after appends = %d, want %d", got, want)
	}
	tr.mu.Lock()
	payload, err := tr.payloadLocked()
	tr.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	full, _ := json.MarshalIndent(transcriptFile{Version: transcriptVersion, Entries: tr.Entries()}, "", "  ")
	if string(payload) != string(full) {
		t.Fatalf("payload differs from MarshalIndent:\n%s\nwant:\n%s", payload, full)
	}
	if err := tr.Prune(300); err != nil {
		t.Fatal(err)
	}
	if got, want := tr.Size(), wantSize(); got != want {
		t.Fatalf("size after prune = %d, want %d", got, want)
	}
	if err := tr.Replace(nil); err != nil {
		t.Fatal(err)
	}
	if got, want := tr.Size(), wantSize(); got != want {
		t.Fatalf("size after replace = %d, want %d", got, want)
	}
}

func TestTranscriptConcurrentAppendSize(t *testing.T) {
	tr := NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			tr.Append(TranscriptEntry{Role: model.RoleUser, Content: "x", Timestamp: time.Now()})
			_ = tr.Size()
			_ = tr.MessageBytes()
		}
	}()
	for i := 0; i < 200; i++ {
		_ = tr.Size()
	}
	<-done
}

// TestTranscriptSaveAsyncCoalescesAndDrains (S31-5) appends while the async
// writer runs: no entry may be lost and the reloaded file must have the same
// size as memory.
func TestTranscriptSaveAsyncCoalescesAndDrains(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "transcript.json")
	tr := NewTranscript(path)
	const n = 100
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			tr.Append(TranscriptEntry{Role: model.RoleAssistant, Content: fmt.Sprintf("writer %d", i), Timestamp: time.Now()})
			tr.SaveAsync()
		}
	}()
	for i := 0; i < n; i++ {
		tr.Append(TranscriptEntry{Role: model.RoleUser, Content: fmt.Sprintf("main %d", i), Timestamp: time.Now()})
		tr.SaveAsync()
	}
	wg.Wait()
	if err := tr.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got := NewTranscript(path)
	if err := got.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Len() != 2*n || got.Len() != tr.Len() {
		t.Fatalf("reloaded %d entries, want %d", got.Len(), tr.Len())
	}
	if got.Size() != tr.Size() {
		t.Fatalf("reloaded size %d != %d", got.Size(), tr.Size())
	}
}

// TestTranscriptSaveAsyncBurstMatchesSave (S31-2) checks the coalesced burst
// writes the same file as one synchronous Save, byte for byte.
func TestTranscriptSaveAsyncBurstMatchesSave(t *testing.T) {
	dir := t.TempDir()
	asyncPath := filepath.Join(dir, "async.json")
	syncPath := filepath.Join(dir, "sync.json")
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	async := NewTranscript(asyncPath)
	syncTr := NewTranscript(syncPath)
	for i := 0; i < 200; i++ {
		e := TranscriptEntry{Role: model.RoleUser, Content: fmt.Sprintf("entry %d", i), Timestamp: now.Add(time.Duration(i) * time.Second)}
		async.Append(e)
		syncTr.Append(e)
	}
	for i := 0; i < 100; i++ {
		async.SaveAsync()
	}
	if err := async.Save(); err != nil {
		t.Fatalf("async Save: %v", err)
	}
	if err := syncTr.Save(); err != nil {
		t.Fatalf("sync Save: %v", err)
	}
	got, err := os.ReadFile(asyncPath)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(syncPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("async burst file differs from synchronous Save (%d vs %d bytes)", len(got), len(want))
	}
}

// TestTranscriptSaveAsyncSkipsNoOpWrite (S31-3) checks a save with no change
// since the last write does not touch the disk.
func TestTranscriptSaveAsyncSkipsNoOpWrite(t *testing.T) {
	tr := NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
	tr.Append(TranscriptEntry{Role: model.RoleUser, Content: "unchanged", Timestamp: time.Now()})
	if err := tr.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	before := transcriptWrites.Load()
	tr.SaveAsync()
	if err := tr.waitSaves(); err != nil {
		t.Fatalf("waitSaves: %v", err)
	}
	if writes := transcriptWrites.Load() - before; writes != 0 {
		t.Fatalf("no-op SaveAsync wrote %d times, want 0", writes)
	}
}

// TestTranscriptSaveAsyncErrorSurfacesOnSave (S31-4) checks a background
// write error is returned by the next Save and cleared afterwards.
func TestTranscriptSaveAsyncErrorSurfacesOnSave(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := NewTranscript(filepath.Join(blocker, "transcript.json"))
	tr.Append(TranscriptEntry{Role: model.RoleUser, Content: "x", Timestamp: time.Now()})
	tr.SaveAsync()
	if err := tr.Save(); err == nil {
		t.Fatal("Save: want the background write error, got nil")
	}
	// The error is cleared: once the path works again the next Save succeeds.
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(blocker, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := tr.Save(); err != nil {
		t.Fatalf("Save after the error was cleared: %v", err)
	}
}

// TestTranscriptReasoningBytes (S55-8) checks that the accounting includes
// reasoning and still equals a recount after append, reload, prune and
// replace.
func TestTranscriptReasoningBytes(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "transcript.json")
	tr := NewTranscript(path)
	recount := func(tr *Transcript) {
		t.Helper()
		n := 0
		for _, e := range tr.Entries() {
			n += encodeMessageBytes(e)
		}
		if got := tr.MessageBytes(); got != n {
			t.Fatalf("MessageBytes %d, recount %d", got, n)
		}
		b, err := json.MarshalIndent(transcriptFile{Version: transcriptVersion, Entries: tr.Entries()}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if got := tr.Size(); got != len(b) {
			t.Fatalf("Size %d, encoded %d", got, len(b))
		}
	}
	thinking := `{"type":"thinking","thinking":"why","signature":"c2ln"}`
	native := json.RawMessage(`[` + thinking + `,{"type":"text","text":"answer"}]`)
	text := &model.Reasoning{Text: "because é", Provider: "p", Model: "m"}
	// A fixed time: the encoded length of the clock's nanoseconds varies.
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tr.Append(TranscriptEntry{Role: model.RoleUser, Content: "q", Timestamp: at})
	tr.Append(TranscriptEntry{Role: model.RoleAssistant, Content: "answer", Reasoning: &model.Reasoning{Native: native, Provider: "p", Model: "m"}, Timestamp: at})
	tr.Append(TranscriptEntry{Role: model.RoleAssistant, Content: "a", Reasoning: text, Timestamp: at})
	recount(tr)
	if got, want := tr.MessageBytes(), len("q"+"answer"+thinking+"a"+text.Text); got != want {
		t.Fatalf("MessageBytes %d, want %d: the reply inside the native array must not count twice", got, want)
	}
	if err := tr.Save(); err != nil {
		t.Fatal(err)
	}

	loaded := NewTranscript(path)
	if err := loaded.Load(); err != nil {
		t.Fatal(err)
	}
	recount(loaded)
	if loaded.MessageBytes() != tr.MessageBytes() || loaded.Size() != tr.Size() {
		t.Fatalf("reloaded %d/%d, want %d/%d", loaded.MessageBytes(), loaded.Size(), tr.MessageBytes(), tr.Size())
	}
	if got := loaded.ModelMessages()[2].Reasoning; got == nil || got.Text != text.Text || got.Provider != "p" {
		t.Fatalf("reloaded reasoning %+v", got)
	}

	// One entry left that is still too large: its reasoning goes first and
	// the content stays.
	if err := loaded.Prune(150); err != nil {
		t.Fatal(err)
	}
	recount(loaded)
	if e := loaded.Entries(); len(e) != 1 || e[0].Content != "a" || e[0].Reasoning != nil {
		t.Fatalf("pruned to %+v", e)
	}
	if text.Text == "" {
		t.Fatal("prune changed the shared value")
	}

	if err := tr.Replace(tr.Entries()[1:]); err != nil {
		t.Fatal(err)
	}
	recount(tr)
}

// A loaded transcript has the encoding it would get entry by entry, whether
// the file is the runtime's own (which is not encoded again) or was written
// by hand.
func TestTranscriptLoadEncoding(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	entries := []TranscriptEntry{
		{Role: model.RoleUser, Content: "end of an entry?\n    },\n    {\n      \"role\": \"user\" <&> \u2028", Timestamp: at, TaskID: "tsk_1"},
		{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: "{\n    },\n    {}"}, {ID: "c2", Name: "bash"}}, Timestamp: at},
		{Role: model.RoleTool, ToolCallID: "c1", Name: "bash", Timestamp: at},
		{Role: model.RoleAssistant, Content: "ok", Reasoning: &model.Reasoning{}, Timestamp: at},
	}
	indented, _ := json.MarshalIndent(transcriptFile{Version: transcriptVersion, Entries: entries}, "", "  ")
	compact, _ := json.Marshal(transcriptFile{Version: transcriptVersion, Entries: entries})
	bare, _ := json.MarshalIndent(entries, "", "  ")
	one, _ := json.MarshalIndent(transcriptFile{Version: transcriptVersion, Entries: entries[:1]}, "", "  ")
	empty, _ := json.MarshalIndent(transcriptFile{Version: transcriptVersion, Entries: entries[:0]}, "", "  ")
	for _, c := range []struct {
		name string
		data []byte
		n    int
		own  bool
	}{
		{"own", indented, 4, true}, {"one entry", one, 1, true}, {"empty", empty, 0, false},
		{"compact", compact, 4, false}, {"bare array", bare, 4, false},
		{"joined entries", bytes.Replace(indented, []byte("\n    },\n    {\n      \"role\": \"tool\""), []byte("\n    }, {\n      \"role\": \"tool\""), 1), 4, false},
	} {
		path := filepath.Join(t.TempDir(), "transcript.json")
		if err := os.WriteFile(path, c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		tr := NewTranscript(path)
		if err := tr.Load(); err != nil {
			t.Fatal(err)
		}
		if got := splitEntries(c.data, c.n) != nil; got != c.own || tr.Len() != c.n {
			t.Errorf("%s: read as it is: %v, %d entries", c.name, got, tr.Len())
		}
		want := NewTranscript("")
		want.resetCacheLocked(tr.Entries())
		tr.Append(TranscriptEntry{Role: model.RoleUser, Content: "next", Timestamp: at})
		want.Append(TranscriptEntry{Role: model.RoleUser, Content: "next", Timestamp: at})
		got, _ := tr.payloadLocked()
		full, _ := want.payloadLocked()
		if !bytes.Equal(got, full) || tr.Size() != want.Size() || tr.MessageBytes() != want.MessageBytes() {
			t.Errorf("%s: loaded\n%s\nwant\n%s", c.name, got, full)
		}
	}
}

// Saving an unchanged transcript again is free; a change is written.
func TestTranscriptSaveIfChanged(t *testing.T) {
	tr := NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
	tr.Append(TranscriptEntry{Role: model.RoleUser, Content: "one"})
	before := transcriptWrites.Load()
	for i, want := range []int64{1, 1, 2} {
		if i == 2 {
			tr.Append(TranscriptEntry{Role: model.RoleUser, Content: "two"})
		}
		if err := tr.saveIfChanged(); err != nil {
			t.Fatal(err)
		}
		if got := transcriptWrites.Load() - before; got != want {
			t.Fatalf("save %d: %d writes, want %d", i, got, want)
		}
	}
}
