//go:build !windows

package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// heldRig is a rewindRig whose git waits, once hold was called, until let is:
// every snapshot stands still meanwhile. It is let go after 20 s by itself.
func heldRig(t *testing.T, commands ...string) (r *rewindRig, hold, let func()) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	bin := t.TempDir()
	held := filepath.Join(bin, "held")
	script := "#!/bin/sh\ncase \"$1\" in --git-dir=*) n=0; while [ -e '" + held + "' ] && [ $n -lt 1000 ]; do n=$((n+1)); sleep 0.02; done;; esac\nexec '" + git + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HELD", held)
	r = newRewindRig(t, commands...)
	let = func() { _ = os.Remove(held) }
	t.Cleanup(let)
	return r, func() { _ = os.WriteFile(held, nil, 0o600) }, let
}

// holdAfter makes a command that changes f and holds the snapshot after it.
func holdAfter(change string) string { return change + "; : > \"$HELD\"" }

// The turn is over when its answer is, not when its files are saved; what the
// person does next still finds the files as the turn left them (card #499).
func TestTheTurnIsOverBeforeItsSnapshot(t *testing.T) {
	r, _, let := heldRig(t, holdAfter("echo turn > a.txt; echo turn > mine.txt"), "echo next > a.txt; echo next > b.txt")
	first := r.turn("", "one") // waits 15 s at most
	if first.State != core.TaskCompleted {
		t.Fatalf("the turn waits for its snapshot: %s", first.State)
	}
	if n := len(taskEvents(t, r.srv, first.ID, "task.completed")); n != 1 {
		t.Fatalf("%d task.completed", n)
	}

	// The person edits a file at once, and sends the next prompt.
	time.Sleep(100 * time.Millisecond) // see newRewindRig
	r.write("mine.txt", "the person's\n")
	next := r.start(first.SessionID, "two", nil)
	time.Sleep(300 * time.Millisecond)
	r.want("a.txt", "turn\n") // its command waits
	time.AfterFunc(100*time.Millisecond, let)
	second := waitTask(t, r.srv, next)
	r.want("a.txt", "next\n")

	recs := r.records(first.SessionID)
	if len(recs) != 2 || recs[0].After == "" || recs[0].Error != "" || len(recs[0].SharedWith)+len(recs[1].SharedWith) != 0 {
		t.Fatalf("records: %+v %+v", recs[0], recs[len(recs)-1])
	}
	// Back to the end of the first turn.
	if code, out := r.call("POST", first.SessionID, map[string]any{"task_id": second.ID, "scope": "files"}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	r.want("a.txt", "turn\n")
	r.want("b.txt", "absent")
	r.want("mine.txt", "the person's\n")
	// Back to before it: the person's edit is not thrown away unasked.
	code, out := r.call("POST", first.SessionID, map[string]any{"task_id": first.ID, "scope": "files"})
	if code != 409 || errCode(out) != "rewind_conflict" {
		t.Fatalf("the person's edit counts as the turn's: %d %v", code, out)
	}
	r.want("mine.txt", "the person's\n")
}

// /rewind and /diff sent while the files are still being saved wait for that.
func TestRewindWaitsForTheSnapshotOfAnEndedTurn(t *testing.T) {
	r, _, let := heldRig(t, holdAfter("echo turn > a.txt"))
	task := r.turn("", "one")
	if task.State != core.TaskCompleted {
		t.Fatalf("the turn waits for its snapshot: %s", task.State)
	}
	time.AfterFunc(300*time.Millisecond, let)
	if ps := r.prompts(task.SessionID); len(ps) != 1 || ps[0]["files"] != 1.0 {
		t.Errorf("prompts: %v", ps)
	}
	if code, out := r.call("POST", task.SessionID, map[string]any{"task_id": task.ID, "scope": "files"}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	r.want("a.txt", "a\n")
}

// A daemon that stops lets the snapshot of the ended turn finish.
func TestStoppingKeepsTheSnapshotOfAnEndedTurn(t *testing.T) {
	r, _, let := heldRig(t, holdAfter("echo turn > a.txt"))
	task := r.turn("", "one")
	if task.State != core.TaskCompleted {
		t.Fatalf("the turn waits for its snapshot: %s", task.State)
	}
	time.AfterFunc(300*time.Millisecond, let)
	r.srv.executor.Close()
	if recs := r.records(task.SessionID); len(recs) != 1 || recs[0].After == "" || recs[0].Files != 1 {
		t.Fatalf("records: %+v", recs[0])
	}
}

// An answer that is whole before the files are even read frees the prompt too.
func TestAnAnswerDoesNotWaitForTheSnapshotBeforeIt(t *testing.T) {
	r, hold, let := heldRig(t)
	hold()
	task := r.turn("", "hello")
	if task.State != core.TaskCompleted {
		t.Fatalf("the turn waits for its snapshot: %s", task.State)
	}
	let()
	if recs := r.records(task.SessionID); len(recs) != 1 || recs[0].Before == "" || recs[0].After != recs[0].Before {
		t.Fatalf("records: %+v", recs)
	}
}

// Nobody reads the events of a turn that is over, so why its files could not be
// saved is told in the next one.
func TestTheNextTurnTellsWhyTheLastWasNotSaved(t *testing.T) {
	r := newRewindRig(t, `echo turn > a.txt; rm -rf "$STORES"; : > "$STORES"`, "true")
	data, err := r.srv.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("STORES", filepath.Join(data, "snapshots"))
	first := r.turn("", "one")
	second := r.turn(first.SessionID, "two")
	if evs := taskEvents(t, r.srv, first.ID, "snapshot.failed"); len(evs) != 0 {
		t.Errorf("first: %+v", evs)
	}
	evs := taskEvents(t, r.srv, second.ID, "snapshot.failed")
	if len(evs) == 0 || evs[0].Data["turn"] != "last" || evs[0].Data["reason"] == "" {
		t.Errorf("second: %+v", evs)
	}
}
