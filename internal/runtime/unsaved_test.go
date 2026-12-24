package runtime

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// fillDisk makes saves of path fail, on any system: a folder with something
// in it is in the way. free puts the file back.
func fillDisk(t *testing.T, path string) (free func()) {
	t.Helper()
	check := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.Rename(path, path+".aside"))
	check(os.MkdirAll(filepath.Join(path, "x"), 0o700))
	return func() {
		check(os.RemoveAll(path))
		check(os.Rename(path+".aside", path))
	}
}

// While the disk is full the file is behind: a turn that saves puts its part
// to what another turn could not save, not to the file.
func TestTwoTurnsOnAFullDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.json")
	var u Unsaved
	open := func() *Transcript {
		t.Helper()
		tr, err := u.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	addSaved(t, open(), sharedEntry(model.RoleUser, "t0", "p0", 1))
	a, b := open(), open()
	addSaved(t, a, sharedEntry(model.RoleUser, "ta", "pa", 10))
	free := fillDisk(t, path)
	addSaved(t, b, sharedEntry(model.RoleUser, "tb", "pb", 20))
	addSaved(t, a, sharedEntry(model.RoleAssistant, "", "aa", 21))
	addSaved(t, b, sharedEntry(model.RoleAssistant, "", "ab", 22))
	const all = "p0 pa aa pb ab"
	if got := texts(open()); got != all {
		t.Fatalf("in memory: %q", got)
	}
	if err := u.Retry(); err == nil || u.Len() != 1 {
		t.Fatalf("saved on a full disk? %v, %d wait", err, u.Len())
	}
	free()
	if err := u.Retry(); err != nil || u.Len() != 0 {
		t.Fatalf("%v, %d wait", err, u.Len())
	}
	if got := texts(openShared(t, path)); got != all {
		t.Fatalf("in the file: %q", got)
	}
	// Both turns go on with the file, which Retry wrote and not they.
	addSaved(t, a, sharedEntry(model.RoleAssistant, "", "a2", 30))
	addSaved(t, b, sharedEntry(model.RoleAssistant, "", "b2", 31))
	if got := texts(openShared(t, path)); got != "p0 pa aa a2 pb ab b2" {
		t.Fatalf("afterwards: %q", got)
	}
}

// Room comes back in one turn's save: it takes along what the other could
// not save, and nothing older is written over it later.
func TestTurnSavesWhatAnotherCouldNot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.json")
	var u Unsaved
	a, _ := u.Open(path)
	addSaved(t, a, sharedEntry(model.RoleUser, "ta", "pa", 10))
	b, _ := u.Open(path)
	free := fillDisk(t, path)
	addSaved(t, a, sharedEntry(model.RoleAssistant, "", "aa", 11))
	free()
	addSaved(t, b, sharedEntry(model.RoleUser, "tb", "pb", 20))
	if err := u.Retry(); err != nil || u.Len() != 0 {
		t.Fatalf("%v, %d wait", err, u.Len())
	}
	if got := texts(openShared(t, path)); got != "pa aa pb" {
		t.Fatalf("%q", got)
	}
}

// Retry runs while two turns save. Run with -race.
func TestRetryNeverWritesAnOlderState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.json")
	var u Unsaved
	a, _ := u.Open(path)
	b, _ := u.Open(path)
	addSaved(t, a, sharedEntry(model.RoleUser, "ta", "pa", 1))
	addSaved(t, b, sharedEntry(model.RoleUser, "tb", "pb", 2))
	free := fillDisk(t, path)
	addSaved(t, a, sharedEntry(model.RoleAssistant, "", "a", 3))
	free()
	var wg sync.WaitGroup
	for _, tr := range []*Transcript{a, b} {
		wg.Go(func() {
			for i := range 20 {
				tr.Append(sharedEntry(model.RoleAssistant, "", "x", 10+i))
				if err := tr.Save(); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Go(func() {
		for range 40 {
			_ = u.Retry()
		}
	})
	wg.Wait()
	if got := openShared(t, path); got.Len() != 43 || u.Len() != 0 {
		t.Fatalf("%d of 43 entries: %s", got.Len(), texts(got))
	}
}

// The empty transcript of a new conversation is made without waiting for the
// disk; when it cannot be made, the conversation starts all the same.
func TestNewTranscriptWithAndWithoutRoom(t *testing.T) {
	dir := t.TempDir()
	var u Unsaved
	path := filepath.Join(dir, "a", "transcript.json")
	tr, err := u.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	before := transcriptWrites.Load()
	if err := ensureTranscriptFile(tr); err != nil {
		t.Fatal(err)
	}
	if n := transcriptWrites.Load() - before; n != 0 {
		t.Errorf("it waited for the disk %d times", n)
	}
	if got := openShared(t, path); got.Len() != 0 {
		t.Errorf("%d entries in a new transcript", got.Len())
	}

	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("no folder refuses a new file here")
	}
	full := filepath.Join(dir, "full")
	if err := os.Mkdir(full, 0o500); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(full, "transcript.json")
	if tr, err = u.Open(path); err != nil {
		t.Fatal(err)
	}
	if err := ensureTranscriptFile(NewTranscript(path)); err == nil {
		t.Error("nothing keeps the transcript, and no error")
	}
	if err := ensureTranscriptFile(tr); err != nil || u.Len() != 1 {
		t.Fatalf("%v, %d wait", err, u.Len())
	}
	addSaved(t, tr, sharedEntry(model.RoleUser, "t0", "p0", 1))
	if err := os.Chmod(full, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := u.Retry(); err != nil || u.Len() != 0 {
		t.Fatalf("%v, %d wait", err, u.Len())
	}
	if got := texts(openShared(t, path)); got != "p0" {
		t.Errorf("in the file: %q", got)
	}
}
