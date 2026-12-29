package main

import (
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/store"
)

// That the list of conversations was rebuilt is said once: to stderr, and on the
// terminal's screen, which hides stderr.
func TestRebuiltIsToldOnce(t *testing.T) {
	dir := t.TempDir()
	said := 0
	tell := func(string) { said++ }
	tellRebuilt(dir, tell)
	if said != 0 || rebuiltSince(dir, nil) != "" {
		t.Fatal("told of nothing")
	}
	(&store.Rebuilt{At: time.Now().UTC(), Kept: "x", Conversations: 2}).Write(dir)
	tellRebuilt(dir, nil) // ONLYBASH_QUIET
	tellRebuilt(dir, tell)
	if said != 1 || rebuiltSince(dir, nil) == "" {
		t.Fatalf("said %d times", said)
	}
	before := store.ReadRebuilt(dir) // the next terminal
	tellRebuilt(dir, tell)
	if said != 1 || rebuiltSince(dir, before) != "" {
		t.Error("told again")
	}
	(&store.Rebuilt{At: time.Now().UTC().Add(time.Hour), Kept: "y"}).Write(dir)
	if rebuiltSince(dir, before) == "" || !store.ReadRebuilt(dir).Told {
		t.Error("the next rebuild is not told")
	}
}
