package snapshot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// S59-6: a person's edits conflict; skip and force do what they say.
func TestPersonsEditsConflict(t *testing.T) {
	setup := func(t *testing.T) *env {
		e := newEnv(t)
		e.repo(map[string]string{"after": "0", "between": "0", "free": "0", "person": "0"})
		e.turn("ses_a", "tsk_1", func() { e.write("after", "1"); e.write("between", "1"); e.write("free", "1") })
		e.write("between", "person")
		e.turn("ses_a", "tsk_2", func() { e.write("free", "2"); e.write("between", "person+agent"); e.write("made", "m") })
		e.write("after", "person")
		e.write("person", "person")
		e.write("made", "person's now")
		return e
	}
	t.Run("refuse", func(t *testing.T) {
		e := setup(t)
		c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_1"})
		if len(c) != 3 || c["after"].Reason != ReasonEditedSince || c["between"].Reason != ReasonEditedBetween || c["made"].Reason != ReasonEditedSince || !c["after"].CanForce {
			t.Fatalf("%+v", c)
		}
	})
	t.Run("skip", func(t *testing.T) {
		e := setup(t)
		res := e.restore(Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictSkip})
		if !slices.Equal(res.Restored, []string{"free"}) || len(res.Skipped) != 3 {
			t.Fatalf("%+v", res)
		}
		e.want("free", "0")
		e.want("after", "person")
		e.want("between", "person+agent")
		e.want("made", "person's now")
		e.want("person", "person")
		// What was skipped still conflicts the next time.
		if c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_1"}); len(c) != 3 {
			t.Fatalf("%+v", c)
		}
	})
	t.Run("force", func(t *testing.T) {
		e := setup(t)
		was := tree(t, e.dir)
		e.restore(Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictForce})
		for _, n := range []string{"free", "after", "between"} {
			e.want(n, "0")
		}
		e.want("made", absent)
		e.want("person", "person") // never a candidate, so never touched
		e.restore(Request{Session: "ses_a", Undo: true})
		if got := tree(t, e.dir); got != was {
			t.Fatalf("undo of a forced restore:\n%s\nwant\n%s", got, was)
		}
	})
}

// S59-7: created files go, folders that were there stay, and undo and redo
// return the same tree.
func TestRestoreAndUndo(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"keep/a": "a", "swap": "file", "folder/x": "x", "gone": "gone"})
	was := tree(t, e.dir)
	e.turn("ses_a", "tsk_1", func() {
		e.write("keep/new", "n")
		e.write("made/deep/er/f", "f")
		e.rm("swap")
		e.write("swap/inner", "a folder now")
		e.rm("folder")
		e.write("folder", "a file now")
		e.rm("gone")
	})
	agent := tree(t, e.dir)
	res := e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	if got := tree(t, e.dir); got != was || len(res.Failed) > 0 {
		t.Fatalf("failed %v, got\n%s\nwant\n%s", res.Failed, got, was)
	}
	for _, want := range []string{agent, was, agent} { // undo, redo, undo
		e.restore(Request{Session: "ses_a", Undo: true})
		if got := tree(t, e.dir); got != want {
			t.Fatalf("undo: got\n%s\nwant\n%s", got, want)
		}
	}
	// A folder that still holds something of the person's stays.
	e.write("made/deep/notes.txt", "mine")
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	e.want("made/deep/notes.txt", "mine")
	e.want("made/deep/er/f", absent)
}

// Going back again, further, after a restore and a new turn, finds no
// conflicts where there are none.
func TestRestoreAcrossEarlierRestore(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "0"})
	e.turn("ses_a", "tsk_1", func() { e.write("a", "1") })
	e.turn("ses_a", "tsk_2", func() { e.write("a", "2"); e.write("b", "2") })
	e.restore(Request{Session: "ses_a", TaskID: "tsk_2"})
	e.want("a", "1")
	e.turn("ses_a", "tsk_3", func() { e.write("a", "3") })
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	e.want("a", "0")
	res := e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	if len(res.Restored)+len(res.Deleted) != 0 {
		t.Fatalf("restoring twice did something: %+v", res)
	}
	// Nothing was done, so the undo is still the one before.
	e.restore(Request{Session: "ses_a", Undo: true})
	e.want("a", "3")
}

// S59-8: nothing is written or deleted through a symlink.
func TestSymlinkedParentIsRefused(t *testing.T) {
	posixOnly(t)
	e := newEnv(t)
	e.repo(map[string]string{"d/x": "x", "d/y": "y"})
	outside := t.TempDir()
	for _, n := range []string{"x", "y", "made"} {
		if err := os.WriteFile(filepath.Join(outside, n), []byte("outside"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e.turn("ses_a", "tsk_1", func() { e.write("d/x", "agent"); e.write("d/made", "agent") })
	e.rm("d")
	if err := os.Symlink(outside, e.path("d")); err != nil {
		t.Fatal(err)
	}
	was := tree(t, outside)
	c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_1"})
	if c["d/x"].Reason != ReasonSymlinkParent || c["d/x"].CanForce {
		t.Fatalf("%+v", c)
	}
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictForce})
	if got := tree(t, outside); got != was {
		t.Fatalf("written outside:\n%s", got)
	}

	// The writer refuses by itself too, should the link appear after the plan.
	root, err := os.OpenRoot(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := remove(root, "d/x", entry{"100644", strings.Repeat("0", 40)}); err == nil {
		t.Fatal("deleted through a symlink")
	}
	if err := remove(root, ".git/HEAD", entry{}); !errors.Is(err, errNotGit) {
		t.Fatalf(".git: %v", err)
	}
}

// S59-8: old content git no longer has is reported, and later snapshots
// store such files themselves.
func TestPrunedBlob(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a", "b": "b"})
	e.settle("a", "b")
	e.turn("ses_a", "tsk_1", func() { e.write("a", "agent"); e.write("b", "agent") })
	blob := e.git("rev-parse", "HEAD:b")
	if err := os.Remove(e.path(".git/objects/" + blob[:2] + "/" + blob[2:])); err != nil {
		t.Fatal(err)
	}
	c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_1"})
	if len(c) != 1 || c["b"].Reason != ReasonMissingBlob || c["b"].CanForce {
		t.Fatalf("%+v", c)
	}
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictForce})
	e.want("a", "a")
	e.want("b", "agent")

	// An unchanged file whose blob is pruned is stored afresh.
	e2 := newEnv(t)
	e2.repo(map[string]string{"a": "a"})
	e2.turn("ses_a", "tsk_1", nil)
	oid := e2.git("rev-parse", "HEAD:a")
	if err := os.Remove(e2.path(".git/objects/" + oid[:2] + "/" + oid[2:])); err != nil {
		t.Fatal(err)
	}
	e2.turn("ses_a", "tsk_2", func() { e2.write("a", "agent") })
	e2.restore(Request{Session: "ses_a", TaskID: "tsk_2"})
	e2.want("a", "a")
}

// A turn that stops ignoring a file must not get it deleted.
func TestUnignoredFilesAreNotNew(t *testing.T) {
	for _, in := range []string{".gitignore", "exclude"} {
		t.Run(in, func(t *testing.T) {
			e := newEnv(t)
			e.repo(map[string]string{"a": "a"})
			rules := in
			if in == "exclude" {
				rules = ".git/info/exclude"
			}
			e.write(rules, "/.env\nbuild/\n")
			e.write(".env", "SECRET=1")
			e.write("build/out", "person's")
			e.turn("ses_a", "tsk_1", func() { e.write(rules, "\n"); e.write("new", "n") })
			if in == "exclude" {
				// The turn's own snapshots both use the rules it began with.
				e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
				e.want(".env", "SECRET=1")
				e.want("build/out", "person's")
				e.want("new", absent)
				return
			}
			c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_1"})
			if c[".env"].Reason != ReasonWasIgnored || c["build/out"].Reason != ReasonWasIgnored || c[".env"].CanForce {
				t.Fatalf("%+v", c)
			}
			e.restore(Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictForce})
			e.want(".env", "SECRET=1")
			e.want("build/out", "person's")
			e.want("new", absent)
		})
	}
}

// A file that became ignored, and is therefore in no snapshot, is not
// overwritten: an undo could not bring it back.
func TestUncapturedFileIsNotOverwritten(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a"})
	e.turn("ses_a", "tsk_1", func() { e.rm("a"); e.write(".gitignore", "a\n") })
	e.write("a", "the person's, ignored now")
	c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_1"})
	if c["a"].Reason != ReasonNotCaptured || c["a"].CanForce {
		t.Fatalf("%+v", c)
	}
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictForce})
	e.want("a", "the person's, ignored now")
	e.want(".gitignore", absent)
}

// Files that could not be read before the turn are not taken for new ones.
func TestUnreadableFiles(t *testing.T) {
	posixOnly(t)
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	e := newEnv(t)
	e.repo(map[string]string{"a": "a"})
	e.write("locked/f", "person's")
	e.write("secret", "person's")
	_ = os.Chmod(e.path("locked"), 0)
	_ = os.Chmod(e.path("secret"), 0)
	t.Cleanup(func() { _ = os.Chmod(e.path("locked"), 0o755) })
	rec := e.turn("ses_a", "tsk_1", func() {
		_ = os.Chmod(e.path("locked"), 0o755)
		_ = os.Chmod(e.path("secret"), 0o644)
	})
	if rec.Error != "" || len(rec.Skipped) != 2 {
		t.Fatalf("%+v", rec)
	}
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictForce})
	e.want("locked/f", "person's")
	e.want("secret", "person's")
}

// An edit that lands between the safety snapshot and the write survives.
func TestEditDuringRestoreSurvives(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a", "b": "b"})
	e.turn("ses_a", "tsk_1", func() { e.write("a", "agent"); e.write("b", "agent"); e.write("c", "agent") })
	hook := e.m.onGit
	e.m.onGit = func(args []string) {
		hook(args)
		if verb(args) == "cat-file" && args[len(args)-1] == "--batch" {
			e.write("a", "person, just now")
		}
		if verb(args) == "check-ignore" {
			e.write("c", "person, just now")
		}
	}
	res := e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	if len(res.Failed) != 2 || !slices.Equal(res.Restored, []string{"b"}) {
		t.Fatalf("%+v", res)
	}
	e.want("a", "person, just now")
	e.want("c", "person, just now")
	e.want("b", "b")
	e.m.onGit = hook
	// The failed files are not part of what an undo takes back.
	e.restore(Request{Session: "ses_a", Undo: true})
	e.want("a", "person, just now")
	e.want("b", "agent")
	if left, _ := filepath.Glob(e.path(".onlybash-restore-*")); len(left) > 0 {
		t.Fatalf("left %v", left)
	}
}

func TestDryRunAndExpectedTree(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a", "other": "o"})
	e.turn("ses_a", "tsk_1", func() { e.write("a", "agent"); e.write("n", "new") })
	was := tree(t, e.dir)
	dry := e.restore(Request{Session: "ses_a", TaskID: "tsk_1", DryRun: true})
	if !dry.DryRun || !slices.Equal(dry.Restored, []string{"a"}) || !slices.Equal(dry.Deleted, []string{"n"}) || tree(t, e.dir) != was {
		t.Fatalf("%+v", dry)
	}
	if _, undo, _ := e.m.Records("ses_a"); undo != "" {
		t.Fatal("a dry run can be undone")
	}
	e.write("a", "person")
	_, err := e.m.Restore(context.Background(), Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictForce, ExpectedTree: dry.Tree})
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("force after a change: %v", err)
	}
	e.want("a", "person")
	e.write("a", "agent")
	e.write("other", "person") // not a file the restore touches
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1", ExpectedTree: dry.Tree})
	e.want("a", "a")
	e.want("other", "person")
}

// No safety snapshot, no restore.
func TestNoSafetySnapshotNoRestore(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a"})
	e.turn("ses_a", "tsk_1", func() { e.write("a", "agent") })
	e.m.limits.NewFiles = 1
	e.write("x", "1")
	e.write("y", "2")
	_, err := e.m.Restore(context.Background(), Request{Session: "ses_a", TaskID: "tsk_1"})
	if err == nil || !strings.Contains(err.Error(), "nothing was restored") {
		t.Fatal(err)
	}
	e.want("a", "agent")
}

// A turn without an "after" (the daemon died) and turns that shared the
// project only conflict.
func TestUnfinishedAndSharedTurns(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a"})
	e.sessionDir("ses_a")
	e.m.Begin(context.Background(), "ses_a", "tsk_1", e.dir, true)
	e.write("a", "agent")
	e.m = e.manager(DefaultLimits()) // a new daemon
	if c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_1"}); c["a"].Reason != ReasonUnfinished || !c["a"].CanForce {
		t.Fatalf("%+v", c)
	}
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictForce})
	e.want("a", "a")

	e.sessionDir("ses_b")
	ctx := context.Background()
	b := e.m.Begin(ctx, "ses_b", "tsk_b", e.dir, true)
	rec := e.turn("ses_a", "tsk_2", func() { e.write("a", "whose?") })
	if _, err := e.m.Restore(ctx, Request{Session: "ses_a", TaskID: "tsk_2"}); !errors.Is(err, ErrProjectBusy) {
		t.Fatalf("restore under another session's turn: %v", err)
	}
	if _, err := e.m.Restore(ctx, Request{Session: "ses_b", TaskID: "tsk_b"}); !errors.Is(err, ErrSessionBusy) {
		t.Fatalf("restore under its own turn: %v", err)
	}
	e.m.End(ctx, b)
	if !slices.Equal(rec.SharedWith, []string{"ses_b"}) || !slices.Equal(e.record("ses_b", "tsk_b").SharedWith, []string{"ses_a"}) {
		t.Fatalf("%v %v", rec.SharedWith, e.record("ses_b", "tsk_b").SharedWith)
	}
	if c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_2"}); c["a"].Reason != ReasonShared {
		t.Fatalf("%+v", c)
	}
}

// A turn waits for a restore to end before it looks at the files.
func TestTurnWaitsForRestore(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a"})
	e.turn("ses_a", "tsk_1", func() { e.write("a", "agent") })
	began := make(chan *Turn, 1)
	res, err := e.m.Restore(context.Background(), Request{Session: "ses_a", TaskID: "tsk_1", Then: func(*Result) error {
		go func() { began <- e.m.Begin(context.Background(), "ses_a", "tsk_2", e.dir, true) }()
		select {
		case <-began:
			t.Error("a turn began during a restore")
		case <-time.After(300 * time.Millisecond):
		}
		return nil
	}})
	if err != nil || len(res.Restored) != 1 {
		t.Fatal(res, err)
	}
	e.m.End(context.Background(), <-began)
	if r := e.record("ses_a", "tsk_2"); r.Files != 0 || r.After == "" {
		t.Fatalf("%+v", r)
	}
}

// A stopped turn has an "after"; a deleted session gets nothing written.
func TestStoppedTurnAndDeletedSession(t *testing.T) {
	e := newEnv(t)
	e.write("a", "a")
	e.sessionDir("ses_a")
	ctx, cancel := context.WithCancel(context.Background())
	tn := e.m.Begin(ctx, "ses_a", "tsk_1", e.dir, true)
	e.write("a", "b")
	cancel()
	e.m.End(ctx, tn)
	if r := e.record("ses_a", "tsk_1"); r.After == "" || r.Files != 1 || r.Insertions != 1 {
		t.Fatalf("%+v", r)
	}
	tn = e.m.Begin(context.Background(), "ses_a", "tsk_2", e.dir, true)
	e.m.Forget(context.Background(), "ses_a")
	_ = os.RemoveAll(filepath.Join(e.data, "sessions", "ses_a"))
	e.m.End(context.Background(), tn)
	if _, err := os.Stat(filepath.Join(e.data, "sessions", "ses_a")); !os.IsNotExist(err) {
		t.Fatal("the deleted session's folder came back")
	}
	if left, _ := os.ReadDir(filepath.Join(e.data, "snapshots")); len(left) > 0 {
		t.Fatalf("left %v", left)
	}
}

func TestResumedTaskKeepsItsFirstSnapshot(t *testing.T) {
	e := newEnv(t)
	e.write("a", "0")
	e.turn("ses_a", "tsk_1", func() { e.write("a", "1") })
	e.turn("ses_a", "tsk_1", func() { e.write("a", "2") })
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	e.want("a", "0")
}

// An index whose trees the store lacks, as an earlier version seeded it with
// git 2.53, costs one snapshot and not all that follow.
func TestIndexWithoutItsTrees(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a", "d/b": "b"})
	e.turn("ses_a", "tsk_1", nil)
	// Any tree that is not there, with the index that names it.
	st := e.m.store(e.m.storeKeys()[0])
	err := st.updateRefs(context.Background(), "update refs/onlybash/ses_a/tsk_x/before "+strings.Repeat("12", 20)+"\n")
	if err == nil {
		t.Fatal("a ref to nothing was written")
	}
	if _, err := os.Stat(e.index()); !os.IsNotExist(err) {
		t.Fatalf("the index is still there: %v", err)
	}
	was := tree(t, e.dir)
	e.turn("ses_a", "tsk_2", func() { e.write("a", "changed"); e.write("d/new", "n") })
	e.restore(Request{Session: "ses_a", TaskID: "tsk_2"})
	if got := tree(t, e.dir); got != was {
		t.Fatalf("got\n%s\nwant\n%s", got, was)
	}
}
