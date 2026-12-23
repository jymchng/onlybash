package snapshot

import (
	"io/fs"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/jymchng/onlybash/internal/disk"
)

// The disk fills half way through a restore: the answer says which files are
// back and which are not, those are as they were, and the same restore again
// does the rest without a question.
func TestRestoreThatStopsHalfWayGoesOn(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "0", "b": "0", "c": "0"})
	e.turn("ses_a", "tsk_1", func() { e.write("a", "1"); e.write("b", "1"); e.write("c", "1"); e.write("made", "m") })
	real, n := e.m.swap, 0
	e.m.swap = func(d disk.Dir, tmp, name string, mode *fs.FileMode) error {
		if n++; n > 1 {
			return &fs.PathError{Op: "write", Path: name, Err: syscall.ENOSPC}
		}
		return real(d, tmp, name, mode)
	}
	req := Request{Session: "ses_a", TaskID: "tsk_1"}
	res := e.restore(req)
	const why = "the disk is full; free some space"
	if !slices.Equal(res.Restored, []string{"a"}) || !slices.Equal(res.Deleted, []string{"made"}) ||
		!slices.Equal(res.Failed, []PathReason{{"b", why}, {"c", why}}) {
		t.Fatalf("%+v", res)
	}
	e.want("a", "0")
	e.want("b", "1")
	e.want("c", "1")
	if left := tree(t, e.dir); strings.Contains(left, ".onlybash-restore") {
		t.Fatalf("a part is left:\n%s", left)
	}
	e.m.swap = real
	if res = e.restore(req); !slices.Equal(res.Restored, []string{"b", "c"}) || len(res.Failed) > 0 {
		t.Fatalf("again: %+v", res)
	}
	e.want("b", "0")
	e.want("c", "0")
}

// A restored file keeps its other names.
func TestRestoreKeepsHardLinks(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "0"})
	if err := os.Link(e.path("a"), e.path("../a2")); err != nil {
		t.Skip("no hard links here: ", err)
	}
	e.turn("ses_a", "tsk_1", func() {
		if err := os.WriteFile(e.path("a"), []byte("1"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	e.want("a", "0")
	e.want("../a2", "0")
}
