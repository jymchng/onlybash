package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/snapshot"
)

func TestRewindThatStoppedHalfWayNamesTheFiles(t *testing.T) {
	text, failed := restoredText(&client.RewindResult{Files: &snapshot.Result{
		Restored: []string{"a"}, Deleted: []string{"made"},
		Failed: []snapshot.PathReason{{Path: "b", Reason: "the disk is full; free some space"}},
	}})
	if !failed {
		t.Error("not shown as a failure")
	}
	for _, want := range []string{"\nRestored: a", "\nDeleted: made", "\nNot restored: b: the disk is full; free some space", "\nThe same rewind again restores the rest."} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in:\n%s", want, text)
		}
	}
}
