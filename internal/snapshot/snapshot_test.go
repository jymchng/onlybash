package snapshot

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func (e *env) names(tree string) []string {
	e.t.Helper()
	p, err := e.m.resolve(context.Background(), e.dir)
	if err != nil {
		e.t.Fatal(err)
	}
	out := gitIn(e.t, e.m.store(p.Key).path, "ls-tree", "-r", "-z", "--name-only", tree)
	return splitZ(out)
}

// S59-1: the project's .git stays byte-identical, times included, through
// snapshots, a restore and an undo.
func TestProjectGitIsNeverWritten(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a.txt": "one\n", "dir/b.txt": "two\n"})
	e.write("staged.txt", "staged\n")
	e.git("add", "staged.txt")
	e.write("a.txt", "person's edit\n")
	// A blob the project already has: finding it must not touch it either.
	e.write("known.txt", "known\n")
	e.git("hash-object", "-w", "known.txt")
	old := time.Now().Add(-48 * time.Hour)
	_ = filepath.WalkDir(e.path(".git"), func(p string, _ os.DirEntry, _ error) error { return os.Chtimes(p, old, old) })
	before := describe(t, e.path(".git"), true)

	e.turn("ses_a", "tsk_1", func() {
		e.write("dir/b.txt", "agent\n")
		e.write("same.txt", "known\n")
		e.rm("staged.txt")
	})
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	e.want("dir/b.txt", "two\n")
	e.want("staged.txt", "staged\n")
	e.want("a.txt", "person's edit\n")
	e.restore(Request{Session: "ses_a", Undo: true})
	e.want("dir/b.txt", "agent\n")
	e.m.Maintain(context.Background(), func() bool { return true })
	if after := describe(t, e.path(".git"), true); after != before {
		t.Fatalf(".git changed:\n%s\n--- was\n%s", after, before)
	}
}

// The project's hooks, filters and config never run.
func TestProjectConfigNeverRuns(t *testing.T) {
	posixOnly(t)
	e := newEnv(t)
	mark := filepath.Join(t.TempDir(), "ran")
	e.repo(map[string]string{"a.txt": "one\n"})
	e.write(".gitattributes", "*.txt filter=evil diff=evil\n")
	e.git("config", "filter.evil.clean", "touch "+mark+"; cat")
	e.git("config", "filter.evil.smudge", "touch "+mark+"; cat")
	e.git("config", "filter.evil.required", "true")
	e.git("config", "diff.evil.textconv", "touch "+mark+"; cat")
	e.git("config", "core.fsmonitor", "touch "+mark)
	for _, h := range []string{"post-index-change", "reference-transaction", "post-checkout"} {
		if err := os.WriteFile(e.path(".git/hooks/"+h), []byte("#!/bin/sh\ntouch "+mark+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.turn("ses_a", "tsk_1", func() { e.write("a.txt", "agent\n") })
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	e.want("a.txt", "one\n")
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("a command from the project's config ran")
	}
}

// S59-2: exact bytes, modes, symlinks and odd names round-trip.
func TestRoundTrip(t *testing.T) {
	posixOnly(t)
	e := newEnv(t)
	files := map[string]string{
		"crlf.txt": "a\r\nb\r\n", "bin": "\x00\x01\xff", "new\nline": "n", ":colon": "c",
		"id.c": "$Id$\n", "a\"b\\c": "q", "ünï/çode": "u", " lead": "s", "glob*[x]": "g", "-dash": "d", "empty": "",
	}
	e.write(".gitattributes", "* text=auto ident eol=lf\n")
	e.repo(files)
	// Not committed: the project's own git refuses this name.
	files["git~1"] = "g"
	e.write("git~1", "g")
	if err := os.Chmod(e.path("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(e.path("id.c"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("crlf.txt", e.path("link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/nowhere/at all", e.path("dangling")); err != nil {
		t.Fatal(err)
	}
	was := tree(t, e.dir)
	rec := e.turn("ses_a", "tsk_1", func() {
		for n := range files {
			e.write(n, "changed\n")
		}
		_ = os.Chmod(e.path("bin"), 0o644)
		e.rm("link")
		e.write("link", "a file now")
		e.rm("dangling")
	})
	if rec.Files != len(files)+2 || rec.Error != "" {
		t.Fatalf("record %+v", rec)
	}
	agent := tree(t, e.dir)
	res := e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	if got := tree(t, e.dir); got != was || len(res.Failed) > 0 {
		t.Fatalf("failed %v\n got:\n%s\nwant:\n%s", res.Failed, got, was)
	}
	e.restore(Request{Session: "ses_a", Undo: true})
	if got := tree(t, e.dir); got != agent {
		t.Fatalf("undo:\n%s\nwant:\n%s", got, agent)
	}
}

// S59-3: all three kinds of ignore file count.
func TestIgnoreFiles(t *testing.T) {
	for _, own := range []bool{true, false} {
		t.Run(fmt.Sprint("configured=", own), func(t *testing.T) {
			e := newEnv(t)
			e.repo(map[string]string{".gitignore": "*.log\n"})
			if own {
				global := filepath.Join(t.TempDir(), "my ignores")
				if err := os.WriteFile(global, []byte("*.priv\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				gitIn(t, e.dir, "config", "--global", "core.excludesFile", global)
			} else {
				dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "git")
				_ = os.MkdirAll(dir, 0o755)
				_ = os.WriteFile(filepath.Join(dir, "ignore"), []byte("*.priv\n"), 0o600)
			}
			if err := os.WriteFile(e.path(".git/info/exclude"), []byte("local-only\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			for _, n := range []string{"x.log", "x.priv", "local-only", "seen.txt"} {
				e.write(n, n)
			}
			rec := e.turn("ses_a", "tsk_1", nil)
			if got := e.names(rec.After); !slices.Equal(got, []string{".gitignore", "seen.txt"}) {
				t.Fatalf("captured %q", got)
			}
		})
	}
}

// S59-3: a project that is a subfolder of a repository stays inside it.
func TestSubfolderProject(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{".gitignore": "*.log\n", "top.txt": "top\n", "pkg/in.txt": "in\n", "pkg2/x": "x\n"})
	e.write("outside.txt", "outside\n")
	sub := e.path("pkg")
	rec := e.turnIn(sub, "ses_a", "tsk_1", func() {
		e.write("pkg/in.txt", "agent\n")
		e.write("pkg/new.txt", "new\n")
		e.write("pkg/x.log", "log\n")
		e.write("top.txt", "agent\n")
		e.write("pkg2/x", "agent\n")
	})
	if rec.Files != 2 || slices.Contains(e.names(rec.After), "outside.txt") {
		t.Fatalf("record %+v, tree %q", rec, e.names(rec.After))
	}
	res := e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	if !slices.Equal(res.Restored, []string{"in.txt"}) || !slices.Equal(res.Deleted, []string{"new.txt"}) {
		t.Fatalf("%+v", res)
	}
	e.want("pkg/in.txt", "in\n")
	e.want("top.txt", "agent\n")
	e.want("pkg2/x", "agent\n")
	e.want("pkg/x.log", "log\n")
}

// S59-4: nested repositories are named, never captured or changed.
func TestNestedRepositories(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a", "tracked/f": "f"})
	for _, n := range []string{"with", "without"} {
		e.write(n+"/file", n)
		gitIn(t, e.path(n), "init", "-q")
	}
	gitIn(t, e.path("with"), "add", "-A")
	gitIn(t, e.path("with"), "commit", "-qm", "x")
	rec := e.turn("ses_a", "tsk_1", func() {
		e.write("with/file", "agent")
		e.write("without/file", "agent")
		e.write("a", "agent")
	})
	if !slices.Equal(rec.Nested, []string{"with", "without"}) || rec.Files != 1 {
		t.Fatalf("record %+v", rec)
	}
	res := e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	if len(res.NotCovered) != 2 {
		t.Fatalf("not covered %+v", res.NotCovered)
	}
	e.want("a", "a")
	e.want("with/file", "agent")

	// A repository that stops being one: its files are not new.
	e.turn("ses_a", "tsk_2", func() { e.rm("without/.git") })
	c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_2"})
	if c["without/file"].Reason != ReasonNested || c["without/file"].CanForce {
		t.Fatalf("conflicts %+v", c)
	}
	// And a tracked folder that becomes one is left alone.
	e.turn("ses_a", "tsk_3", func() {
		e.write("tracked/f", "agent")
		gitIn(t, e.path("tracked"), "init", "-q")
	})
	e.restore(Request{Session: "ses_a", TaskID: "tsk_3", OnConflict: OnConflictForce})
	e.want("tracked/f", "agent")
}

func TestSubmodulesAreLeftOut(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a"})
	oid := e.git("rev-parse", "HEAD")
	e.git("update-index", "--add", "--cacheinfo", "160000,"+oid+",sub")
	e.git("commit", "-qm", "sub")
	rec := e.turn("ses_a", "tsk_1", func() { e.write("a", "b") })
	if got := e.names(rec.Before); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("captured %q", got)
	}
}

// S59-5: nothing is hashed or stored when nothing changed.
func TestUnchangedSnapshotHashesNothing(t *testing.T) {
	e := newEnv(t)
	files := map[string]string{}
	for i := range 50 {
		files[fmt.Sprintf("d%d/f", i)] = fmt.Sprint(i)
	}
	e.repo(files)
	e.write("untracked", "u")
	first := e.turn("ses_a", "tsk_1", nil)
	p, _ := e.m.resolve(context.Background(), e.dir)
	store := e.m.store(p.Key).path
	debug := gitIn(t, store, "--work-tree="+e.dir, "ls-files", "--debug")
	if strings.Contains(debug, "mtime: 0:0") {
		t.Fatal("the index has no file times: every snapshot hashes every file")
	}
	e.gits = nil
	second := e.turn("ses_a", "tsk_2", nil)
	if second.Before != first.After || second.After != first.After || second.Files != 0 {
		t.Fatalf("%+v", second)
	}
	n := 0
	for _, g := range e.gits {
		if g == "update-index" {
			n++
		}
	}
	if n != 2 { // one refresh each, nothing added
		t.Fatalf("%d index updates: %q", n, e.gits)
	}
}

// S59-5: each bound records its reason and lets the turn go on.
func TestLimits(t *testing.T) {
	small := DefaultLimits()
	small.Files, small.NewFiles, small.NewBytes, small.FileBytes = 20, 5, 100, 40
	for _, c := range []struct {
		name  string
		setup func(e *env)
		want  string
	}{
		{"untracked files", func(e *env) {
			for i := range 21 {
				e.write(fmt.Sprint(i), "")
			}
		}, "more than 20 files"},
		{"tracked files", func(e *env) {
			f := map[string]string{}
			for i := range 21 {
				f[fmt.Sprint(i)] = ""
			}
			e.repo(f)
		}, "more than 20 files"},
		{"new files", func(e *env) {
			for i := range 6 {
				e.write(fmt.Sprint(i), "")
			}
		}, "more than 5 new or changed files"},
		{"new bytes", func(e *env) {
			for i := range 4 {
				e.write(fmt.Sprint(i), strings.Repeat("x", 30))
			}
		}, "MB of new or changed files"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.m = e.manager(small)
			c.setup(e)
			for _, id := range []string{"tsk_1", "tsk_2"} { // the second time too
				rec := e.turn("ses_a", id, nil)
				if rec.Before != "" || !strings.Contains(rec.Error, c.want) {
					t.Fatalf("record %+v", rec)
				}
			}
			_, err := e.m.Restore(context.Background(), Request{Session: "ses_a", TaskID: "tsk_1"})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("restore: %v", err)
			}
		})
	}
	t.Run("large file", func(t *testing.T) {
		e := newEnv(t)
		e.m = e.manager(small)
		big := strings.Repeat("x", 41)
		e.write("big", big)
		rec := e.turn("ses_a", "tsk_1", func() { e.write("big", "small now") })
		if !slices.Equal(rec.Skipped, []Skipped{{"big", ReasonTooLarge}}) {
			t.Fatalf("record %+v", rec)
		}
		// It looks new in "after", but it was there before: never deleted.
		c := e.conflicts(Request{Session: "ses_a", TaskID: "tsk_1"})
		if c["big"].CanForce {
			t.Fatalf("%+v", c)
		}
		e.restore(Request{Session: "ses_a", TaskID: "tsk_1", OnConflict: OnConflictForce})
		e.want("big", "small now")
	})
}

// S59-5: a timeout kills git, leaves no lock and turns the project off,
// while a restore may still try.
func TestTimeout(t *testing.T) {
	posixOnly(t)
	e := newEnv(t)
	e.repo(map[string]string{"a": "a"})
	e.turn("ses_a", "tsk_1", func() { e.write("a", "b") })
	real := e.m.git
	slow := filepath.Join(t.TempDir(), "git")
	script := `#!/bin/sh
case "$*" in *update-index*--refresh*) for a; do case "$a" in --git-dir=*) : > "${a#--git-dir=}/index.lock";; esac; done; sleep 20 & echo $! > "$0.sleep"; wait; : > "$0.waited";; esac
exec ` + real + ` "$@"
`
	if err := os.WriteFile(slow, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	e.m.git, e.m.limits.Time = slow, 300*time.Millisecond
	rec := e.turn("ses_a", "tsk_2", nil)
	if b, err := os.ReadFile(slow + ".sleep"); err != nil {
		t.Error(err)
	} else if pid, _ := strconv.Atoi(strings.TrimSpace(string(b))); pid > 0 {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill() // only git itself was killed
		}
	}
	if _, err := os.Stat(slow + ".waited"); !strings.Contains(rec.Error, "too long") || err == nil {
		t.Fatalf("git ran to its end: %v, %+v", err == nil, rec)
	}
	if l, _ := filepath.Glob(filepath.Join(e.data, "snapshots", "*", "*.lock")); len(l) > 0 {
		t.Fatalf("locks left: %v", l)
	}
	e.m.git = real
	if rec := e.turn("ses_a", "tsk_3", nil); !strings.Contains(rec.Error, "off until the daemon restarts") {
		t.Fatalf("%+v", rec)
	}
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	e.want("a", "a")
}

// Two worktrees of one repository, and a project without git.
func TestLinkedWorktreeAndPlainFolder(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a"})
	wt := filepath.Join(t.TempDir(), "wt")
	e.git("worktree", "add", "-q", "-b", "other", wt)
	main := e.dir
	e.dir = wt
	e.turn("ses_a", "tsk_1", func() { e.write("a", "b") })
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	e.want("a", "a")
	e.dir = main

	plain := t.TempDir()
	e.dir = plain
	e.write("a", "a")
	e.turn("ses_b", "tsk_1", func() {
		e.write("a", "b")
		e.git("init", "-q") // becomes a repository on the way
	})
	e.turn("ses_b", "tsk_2", func() { e.write("a", "c") })
	e.restore(Request{Session: "ses_b", TaskID: "tsk_1"})
	e.want("a", "a")
}

func TestUnsupportedFolders(t *testing.T) {
	e := newEnv(t)
	home, _ := os.UserHomeDir()
	for dir, want := range map[string]string{
		string(filepath.Separator): "root of the filesystem", home: "home folder",
		e.data: "data directory", filepath.Dir(e.data): "data directory", "": "no project folder",
	} {
		if got := e.m.Unsupported(dir); !strings.Contains(got, want) {
			t.Errorf("%q: %q", dir, got)
		}
		if e.m.Begin(context.Background(), "ses_a", "tsk_1", dir, true) != nil {
			t.Errorf("%q: a turn was recorded", dir)
		}
	}
	if len(e.gits) > 0 {
		t.Fatalf("git ran: %q", e.gits)
	}
	if fi, err := os.Stat(filepath.Join(e.data, "snapshots")); err == nil {
		t.Fatalf("%s exists", fi.Name())
	}
}

func TestStoreIsPrivateAndRemovedWithItsSessions(t *testing.T) {
	e := newEnv(t)
	e.write("a", "a")
	e.turn("ses_a", "tsk_1", func() { e.write("a", "b") })
	e.turn("ses_b", "tsk_2", func() { e.write("a", "c") })
	stores, _ := filepath.Glob(filepath.Join(e.data, "snapshots", "*.git"))
	if len(stores) != 1 {
		t.Fatalf("stores %v", stores)
	}
	if fi, _ := os.Stat(stores[0]); posixModes() && fi.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v", fi.Mode())
	}
	e.m.Forget(context.Background(), "ses_a")
	if refs := gitIn(t, stores[0], "for-each-ref"); strings.Contains(refs, "ses_a") || !strings.Contains(refs, "ses_b") {
		t.Fatalf("refs:\n%s", refs)
	}
	e.m.Forget(context.Background(), "ses_b")
	if _, err := os.Stat(stores[0]); !os.IsNotExist(err) {
		t.Fatalf("the empty store stays: %v", err)
	}
}

func TestTurnLimitAndMaintenance(t *testing.T) {
	e := newEnv(t)
	lim := DefaultLimits()
	lim.Turns = 2
	e.m = e.manager(lim)
	for i := range 4 {
		e.turn("ses_a", fmt.Sprint("tsk_", i), func() { e.write("a", fmt.Sprint(i)) })
	}
	recs, _, _ := e.m.Records("ses_a")
	stores, _ := filepath.Glob(filepath.Join(e.data, "snapshots", "*.git"))
	refs := gitIn(t, stores[0], "for-each-ref", "--format=%(refname)")
	if len(recs) != 2 || recs[0].ID != "tsk_2" || strings.Contains(refs, "tsk_1") || !strings.Contains(refs, "tsk_2") {
		t.Fatalf("%d records, refs:\n%s", len(recs), refs)
	}
	e.turn("ses_gone", "tsk_9", nil)
	if err := os.RemoveAll(filepath.Join(e.data, "sessions", "ses_gone")); err != nil {
		t.Fatal(err)
	}
	e.m.Maintain(context.Background(), func() bool { return false })
	if refs := gitIn(t, stores[0], "for-each-ref"); !strings.Contains(refs, "ses_gone") {
		t.Fatal("maintenance ran while busy")
	}
	e.m.Maintain(context.Background(), func() bool { return true })
	if refs := gitIn(t, stores[0], "for-each-ref"); strings.Contains(refs, "ses_gone") || !strings.Contains(refs, "ses_a") {
		t.Fatalf("refs:\n%s", refs)
	}
	// Past the size limit the oldest go first, and their records say why.
	e.m.limits.StoreSize = 1
	e.m.Maintain(context.Background(), func() bool { return true })
	recs, _, _ = e.m.Records("ses_a")
	if recs[0].Before != "" || !strings.Contains(recs[0].Error, "size limit") {
		t.Fatalf("%+v", recs[0])
	}
}

// gc keeps what the refs and the index hold, borrowed objects included.
func TestRestoreAfterGC(t *testing.T) {
	e := newEnv(t)
	e.repo(map[string]string{"a": "a", "b/c": "c"})
	e.turn("ses_a", "tsk_1", func() { e.write("a", "1"); e.write("n", "n") })
	e.turn("ses_a", "tsk_2", func() { e.write("a", "2"); e.rm("b") })
	p, _ := e.m.resolve(context.Background(), e.dir)
	s := e.m.store(p.Key)
	if !e.m.gc(context.Background(), s) {
		t.Fatal("gc failed")
	}
	if packs, _ := filepath.Glob(filepath.Join(s.path, "objects", "pack", "*.pack")); len(packs) == 0 {
		t.Fatal("gc packed nothing")
	}
	e.restore(Request{Session: "ses_a", TaskID: "tsk_1"})
	e.want("a", "a")
	e.want("b/c", "c")
	e.want("n", absent)
}
