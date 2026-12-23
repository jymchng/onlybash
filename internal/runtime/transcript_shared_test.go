package runtime

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

func sharedEntry(role, task, text string, at int) TranscriptEntry {
	return TranscriptEntry{Role: role, TaskID: task, Content: text, Timestamp: time.Unix(int64(at), 0).UTC()}
}

func openShared(t *testing.T, path string) *Transcript {
	t.Helper()
	tr := NewTranscript(path)
	if err := tr.Load(); err != nil {
		t.Fatal(err)
	}
	return tr
}

func addSaved(t *testing.T, tr *Transcript, e TranscriptEntry) {
	t.Helper()
	tr.Append(e)
	if err := tr.Save(); err != nil {
		t.Fatal(err)
	}
}

func texts(tr *Transcript) string {
	var out []string
	for _, e := range tr.Entries() {
		out = append(out, e.Content)
	}
	return strings.Join(out, " ")
}

func TestTranscriptOfTwoTurns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.json")
	addSaved(t, openShared(t, path), sharedEntry(model.RoleUser, "t0", "p0", 1))

	// a waits for an answer (it wrote its prompt and a call) while b runs.
	a := openShared(t, path)
	addSaved(t, a, sharedEntry(model.RoleUser, "ta", "pa", 10))
	addSaved(t, a, sharedEntry(model.RoleAssistant, "", "ask", 11))
	b := openShared(t, path)
	addSaved(t, b, sharedEntry(model.RoleUser, "tb", "pb", 20))
	addSaved(t, a, sharedEntry(model.RoleTool, "", "answered", 21))
	addSaved(t, b, sharedEntry(model.RoleAssistant, "", "ab", 22))
	if got := texts(openShared(t, path)); got != "p0 pa ask answered pb ab" {
		t.Fatalf("b wrote last: %q", got)
	}
	addSaved(t, a, sharedEntry(model.RoleAssistant, "", "aa", 23))
	if got := texts(openShared(t, path)); got != "p0 pa ask answered aa pb ab" {
		t.Fatalf("a wrote last: %q", got)
	}
	// Neither turn's own view changed under its model.
	if got := texts(a); got != "p0 pa ask answered aa" {
		t.Fatalf("a: %q", got)
	}
}

// Two first turns of a session that had no transcript yet.
func TestTranscriptOfTwoFirstTurns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.json")
	a, b := openShared(t, path), openShared(t, path)
	addSaved(t, a, sharedEntry(model.RoleUser, "ta", "pa", 10))
	addSaved(t, b, sharedEntry(model.RoleUser, "tb", "pb", 20))
	if got := texts(openShared(t, path)); got != "pa pb" {
		t.Fatalf("%q", got)
	}
}

// What a turn summarised away does not come back because another one wrote.
func TestTranscriptOfTwoTurnsAfterCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.json")
	addSaved(t, openShared(t, path), sharedEntry(model.RoleUser, "t0", "p0", 1))
	a, b := openShared(t, path), openShared(t, path)
	addSaved(t, a, sharedEntry(model.RoleUser, "ta", "pa", 10))
	addSaved(t, b, sharedEntry(model.RoleUser, "tb", "pb", 20))
	if err := a.Replace([]TranscriptEntry{sharedEntry(model.RoleUser, "", "summary", 21), sharedEntry(model.RoleUser, "ta", "pa", 10)}); err != nil {
		t.Fatal(err)
	}
	if got := texts(openShared(t, path)); got != "summary pa pb" {
		t.Fatalf("%q", got)
	}
}

// S196: with two turns in a session a message goes to the one it was typed
// into, and one turn's end does not close the other's inbox.
func TestInboxOfTwoTurns(t *testing.T) {
	s := NewShells()
	s.OpenInbox("ses", "ta")
	s.OpenInbox("ses", "tb")
	if !s.PostUserMessage("ses", UserMessage{ID: "1", Text: "to a", TaskID: "ta"}) ||
		!s.PostUserMessage("ses", UserMessage{ID: "2", Text: "to the newest"}) ||
		s.PostUserMessage("ses", UserMessage{ID: "3", Text: "x", TaskID: "tc"}) {
		t.Fatal("posts")
	}
	if got := s.CloseInbox("ses", "tb"); len(got) != 1 || got[0].ID != "2" {
		t.Fatalf("b: %v", got)
	}
	if got := s.CloseInbox("ses", "tb"); got != nil {
		t.Fatalf("b again: %v", got)
	}
	if s.PostUserMessage("ses", UserMessage{Text: "late", TaskID: "tb"}) {
		t.Fatal("b is closed")
	}
	if got := s.TakeUserMessages("ses", "ta"); len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("a: %v", got)
	}
}
