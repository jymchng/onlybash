package snapshot

import (
	"context"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"
)

// tick is more than the clocks of a virtual machine's processors differ.
const tick = 200 * time.Millisecond

// What a person changes between the end of a turn and its snapshot is not the
// turn's: a rewind asks before it throws that away (card #499).
func TestWhatChangesOnceTheTurnIsOverIsNotTheTurns(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"both": "0\n", "gone": "0\n", "moved": "0\n", "turn": "0\n", "dir/kept": "kept\n", "dir/left": "0\n"})
	e.sessionDir("ses_1")
	ctx := context.Background()
	turn := e.m.Begin(ctx, "ses_1", "tsk_1", e.dir, true)
	for _, f := range []string{"both", "turn", "made"} {
		e.write(f, "the turn's\n")
	}
	time.Sleep(tick)
	e.m.Over(turn)
	time.Sleep(tick)
	e.write("both", "the person's\n")
	e.write("new", "the person's\n")
	e.rm("dir/left")
	old := e.path("dir/kept")
	if err := os.Chtimes(old, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(old, e.path("moved")); err != nil { // its own time stays old
		t.Fatal(err)
	}
	e.m.End(ctx, turn)

	want := []string{"both", "dir/kept", "dir/left", "moved", "new"}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		want = slices.DeleteFunc(want, func(s string) bool { return s == "moved" })
	}
	if got := e.record("ses_1", "tsk_1").Late; !slices.Equal(got, want) {
		t.Fatalf("late: %v, want %v", got, want)
	}
	c := e.conflicts(Request{Session: "ses_1", TaskID: "tsk_1"})
	for _, f := range want {
		if c[f].Reason != ReasonEditedSince {
			t.Errorf("%s: %+v", f, c[f])
		}
	}
	if len(c) != len(want) {
		t.Errorf("conflicts: %+v", c)
	}
}

// A turn that ends in the usual way has nothing late.
func TestTheTurnsOwnLastWriteIsNotLate(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "0\n", "d/b": "0\n"})
	for _, id := range []string{"tsk_1", "tsk_2", "tsk_3"} {
		e.sessionDir("ses_1")
		turn := e.m.Begin(context.Background(), "ses_1", id, e.dir, true)
		e.write("a", id)
		e.write("d/b", id)
		e.write(id, id)
		time.Sleep(tick)
		e.m.Over(turn)
		e.m.End(context.Background(), turn)
		rec := e.record("ses_1", id)
		if len(rec.Late) != 0 || rec.Files != 3 {
			t.Fatalf("%+v", rec)
		}
	}
	e.restore(Request{Session: "ses_1", TaskID: "tsk_2"})
	e.want("a", "tsk_1")
}

// The next turn of a conversation takes no snapshot, and so changes nothing,
// before the one before it has its own; it does not count as working beside it.
func TestTheNextTurnWaitsForTheSnapshotOfTheLast(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "0\n"})
	e.sessionDir("ses_1")
	ctx := context.Background()
	first := e.m.Begin(ctx, "ses_1", "tsk_1", e.dir, true)
	e.write("a", "first\n")
	e.m.Over(first)
	began := make(chan *Turn, 1)
	read := make(chan []*Record, 1)
	go func() { began <- e.m.Begin(ctx, "ses_1", "tsk_2", e.dir, true) }()
	go func() { recs, _, _ := e.m.Records("ses_1"); read <- recs }()
	select {
	case <-began:
		t.Fatal("the next turn began")
	case <-read:
		t.Fatal("the records were read without the end of the turn")
	case <-time.After(200 * time.Millisecond):
	}
	e.m.End(ctx, first)
	second := <-began
	if recs := <-read; recs[0].After == "" {
		t.Errorf("%+v", recs[0])
	}
	e.write("a", "second\n")
	e.m.End(ctx, second)
	one, two := e.record("ses_1", "tsk_1"), e.record("ses_1", "tsk_2")
	if one.After != two.Before || one.After == two.After || len(one.SharedWith)+len(two.SharedWith) != 0 {
		t.Fatalf("%+v\n%+v", one, two)
	}
	e.restore(Request{Session: "ses_1", TaskID: "tsk_2"})
	e.want("a", "first\n")
}

// A daemon that is killed between the end of a turn and its snapshot: the
// turn's files are only put back when the person says so.
func TestKilledBeforeTheSnapshotOfAnEndedTurn(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "0\n"})
	e.sessionDir("ses_1")
	turn := e.m.Begin(context.Background(), "ses_1", "tsk_1", e.dir, true)
	e.write("a", "the turn's\n")
	e.m.Over(turn)
	e.m = e.manager(e.m.limits)
	if turns, err := e.m.Turns("ses_1"); err != nil || !turns.Unfinished("tsk_1") || turns.Unfinished("tsk_2") {
		t.Fatalf("it is not said to be unfinished: %v", err)
	}
	req := Request{Session: "ses_1", TaskID: "tsk_1"}
	if c := e.conflicts(req); len(c) != 1 || c["a"].Reason != ReasonUnfinished || !c["a"].CanForce {
		t.Fatalf("%+v", c)
	}
	req.OnConflict = OnConflictForce
	e.restore(req)
	e.want("a", "0\n")
}

// Two short turns of a conversation can both be over before the first has even
// read the files: they do not wait for each other.
func TestTwoTurnsThatAreOverDoNotWaitForEachOther(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "0\n"})
	e.sessionDir("ses_1")
	ctx := context.Background()
	first := e.m.Join(ctx, "ses_1", "tsk_1", e.dir, true)
	second := e.m.Join(ctx, "ses_1", "tsk_2", e.dir, true)
	e.m.Over(first)
	e.m.Over(second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.m.Take(second)
		e.m.End(ctx, second)
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		e.m.Take(first)
		e.m.End(ctx, first)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("they wait for each other")
	}
	recs, _, err := e.m.Records("ses_1")
	if err != nil || len(recs) != 2 || recs[0].ID != "tsk_1" || recs[0].After == "" || recs[1].After == "" {
		t.Fatalf("%v %+v", err, recs)
	}
}
