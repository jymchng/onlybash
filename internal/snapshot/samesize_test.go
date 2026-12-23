package snapshot

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// index is the one store's index.
func (e *env) index() string {
	e.t.Helper()
	keys := e.m.storeKeys()
	if len(keys) != 1 {
		e.t.Fatalf("stores: %v", keys)
	}
	return filepath.Join(e.m.store(keys[0]).path, "index")
}

// blindToChangeTime makes git go by a file's modification time and size
// alone. No test can set the change time, and one second is as fine as git
// looks: without this, a miss would depend on when in a second a test runs.
func (e *env) blindToChangeTime() {
	e.t.Helper()
	f, err := os.OpenFile(filepath.Join(filepath.Dir(e.index()), "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("[core]\n\ttrustctime = false\n"); err != nil {
		e.t.Fatal(err)
	}
}

// show is a file as a snapshot's tree has it.
func (e *env) show(tree, name string) string {
	e.t.Helper()
	return gitIn(e.t, filepath.Dir(e.index()), "cat-file", "-p", tree+":"+name)
}

func (e *env) writeAt(name, content string, at time.Time) {
	e.t.Helper()
	e.write(name, content)
	if err := os.Chtimes(e.path(name), at, at); err != nil {
		e.t.Fatal(err)
	}
}

// S59-13: an edit that leaves size and time as they were is seen by every
// snapshot and by the conflict check, whether the file's time is before, at
// or after that of the index.
func TestEditOfTheSameSizeIsSeen(t *testing.T) {
	for name, off := range map[string]time.Duration{"older": -1500 * time.Millisecond, "equal": 0, "newer": 2 * time.Second} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.repo(map[string]string{"f": "0", "g": "0"})
			e.turn("ses_a", "tsk_0", nil)
			e.blindToChangeTime()

			at := time.Now().Add(off)
			r1 := e.turn("ses_a", "tsk_1", func() { e.writeAt("f", "1", at) })
			// A person's edit between the turns, then the agent's.
			e.writeAt("f", "2", at)
			r2 := e.turn("ses_a", "tsk_2", func() { e.writeAt("f", "3", at) })
			for i, tree := range []string{r1.After, r2.Before, r2.After} {
				if got, want := e.show(tree, "f"), string(rune('1'+i)); got != want {
					t.Errorf("snapshot %d holds %q, want %q", i, got, want)
				}
			}
			// A person's edit after the last turn.
			e.writeAt("f", "4", at)
			c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_2"})
			if c["f"].Reason != ReasonEditedSince {
				t.Errorf("conflicts: %+v", c)
			}
			e.want("f", "4")
			e.restore(Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictForce})
			e.want("f", "0")
			e.restore(Request{Session: "ses_a", Undo: true})
			e.want("f", "4")
		})
	}
}

// The same for a file over the size limit, which is recognised by size and
// time alone once it is known to differ.
func TestEditOfALargeFileOfTheSameSizeIsSeen(t *testing.T) {
	e := newEnv(t)
	e.m = e.manager(Limits{Files: 100, FileBytes: 10, NewFiles: 10, NewBytes: 1000, Time: 20 * time.Second, Turns: 10, StoreSize: 1 << 30, TotalSize: 1 << 30})
	was, is := strings.Repeat("0", 50), strings.Repeat("1", 50)
	e.repo(map[string]string{"small": "0"})
	at := time.Now().Add(-1500 * time.Millisecond)
	e.writeAt("large", was, at)
	e.git("add", "large")
	e.git("commit", "-q", "-m", "large")
	e.turn("ses_a", "tsk_0", nil)
	e.blindToChangeTime()
	for _, id := range []string{"tsk_1", "tsk_2"} {
		r := e.turn("ses_a", id, func() { e.writeAt("large", is, at) })
		if len(r.Skipped) != 1 || r.Skipped[0] != (Skipped{Path: "large", Reason: ReasonTooLarge}) {
			t.Errorf("%s: skipped %+v", id, r.Skipped)
		}
	}
}

// compared is how many files git reads to compare them in the next look.
func (e *env) compared() (n int) {
	e.t.Helper()
	fi, err := os.Stat(e.index())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, l := range strings.Split(gitIn(e.t, filepath.Dir(e.index()), "ls-files", "--debug"), "\n") {
		var sec, nsec int64
		if _, err := fmt.Sscanf(strings.TrimSpace(l), "mtime: %d:%d", &sec, &nsec); err == nil && sec >= fi.ModTime().Unix() {
			n++
		}
	}
	return n
}

// S59-14: what is compared is what was just written, and that only until its
// time is past. The daemon's restart does not change that.
func TestFewFilesAreCompared(t *testing.T) {
	files := 300
	if n, err := strconv.Atoi(os.Getenv("ONLYBASH_TEST_FILES")); err == nil {
		files = n
	}
	e := newEnv(t)
	e.m = e.manager(Limits{Files: 100_000, FileBytes: 1000, NewFiles: 100, NewBytes: 1 << 20, Time: time.Minute, Turns: 20, StoreSize: 1 << 30, TotalSize: 1 << 30})
	all := map[string]string{}
	for i := range files {
		all[fmt.Sprintf("d%d/f%d", i%50, i)] = fmt.Sprint(i)
	}
	e.repo(all)
	old, recent := time.Now().Add(-time.Hour), time.Now().Add(-10*time.Second)
	for n := range all {
		if err := os.Chtimes(e.path(n), old, old); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, want int) {
		t.Helper()
		if n := e.compared(); n != want {
			t.Errorf("%s: %d files are compared, want %d", when, n, want)
		}
	}
	// later is what the clock does while nobody works.
	later := func() {
		for _, k := range e.m.storeKeys() {
			e.m.store(k).doubted = e.m.store(k).doubted.Add(-clockSlack)
		}
	}
	e.turn("ses_a", "tsk_1", nil)
	check("all files have one time", files)
	later()
	e.gits = nil
	e.turn("ses_a", "tsk_2", nil)
	check("an unchanged project", 0)
	if len(e.gits) == 0 || e.count("update-index") != 0 {
		t.Errorf("%q", e.gits)
	}
	t.Logf("git commands of an unchanged turn: %q", e.gits)

	e.turn("ses_a", "tsk_3", func() { e.writeAt("d1/f1", "x", recent); e.writeAt("new", "y", recent) })
	check("two files written", 2)
	later()
	e.turn("ses_a", "tsk_4", nil)
	check("later", 0)

	e.m = e.manager(e.m.limits)
	e.turn("ses_a", "tsk_5", nil)
	check("after a restart", 2)
	later()
	e.turn("ses_a", "tsk_6", nil)
	check("later again", 0)
}

// An index is read with either hash and names of any length.
func TestNewestEntry(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			e := newEnv(t)
			if err := exec.Command("git", "init", "-q", "--object-format="+format, e.dir).Run(); err != nil {
				t.Fatal(err)
			}
			at := time.Now().Truncate(time.Second).Add(-time.Hour)
			for i := 1; i <= 20; i++ {
				e.writeAt(strings.Repeat("n", i), "x", at.Add(time.Duration(i)*time.Second))
			}
			e.writeAt("future", "x", at.Add(48*time.Hour))
			e.git("add", "-A")
			index := filepath.Join(e.dir, ".git", "index")
			got, err := newestEntry(index, format, time.Now())
			if want := at.Add(20 * time.Second); err != nil || !got.Equal(want) {
				t.Fatalf("%v %v, want %v", got, err, want)
			}
			b, err := os.ReadFile(index)
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range []int{0, 11, 50, 100} {
				if err := os.WriteFile(index, b[:n], 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := newestEntry(index, format, time.Now()); err == nil {
					t.Errorf("%d bytes of an index were accepted", n)
				}
			}
		})
	}
}

// A store keeps its hash when the project folder becomes a new repository
// with the other one.
func TestIndexOfAnotherFormat(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"f": "0"})
	e.turn("ses_a", "tsk_1", nil)
	e.rm(".git")
	e.git("init", "-q", "--object-format=sha256")
	now := time.Now()
	r := e.turn("ses_a", "tsk_2", func() {
		for i := range 20 {
			e.writeAt(strings.Repeat("a", i+1), "old", now.Add(-time.Hour))
		}
		e.writeAt("f", "1", now.Add(-10*time.Second))
	})
	if r.Error != "" || r.Files != 21 {
		t.Fatalf("%+v", r)
	}
	if n := e.compared(); n != 1 {
		t.Fatalf("%d files are compared, want the newest", n)
	}
}
