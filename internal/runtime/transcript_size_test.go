package runtime

import (
	"encoding/json"
	"path/filepath"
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

func TestTranscriptSaveAsyncCoalescesAndDrains(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "transcript.json")
	tr := NewTranscript(path)
	for i := 0; i < 20; i++ {
		tr.Append(TranscriptEntry{Role: model.RoleUser, Content: string(rune('a' + i)), Timestamp: time.Now()})
		tr.SaveAsync()
	}
	if err := tr.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got := NewTranscript(path)
	if err := got.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Len() != 20 {
		t.Fatalf("reloaded %d entries, want 20", got.Len())
	}
	if got.Size() != tr.Size() {
		t.Fatalf("reloaded size %d != %d", got.Size(), tr.Size())
	}
}
