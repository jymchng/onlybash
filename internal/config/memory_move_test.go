package config

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/memory"
)

// notesRepo is a repository with worktrees, and a store of notes.
type notesRepo struct {
	t          *testing.T
	home, main string
}

func newNotesRepo(t *testing.T) *notesRepo {
	t.Helper()
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &notesRepo{t: t, home: filepath.Join(real, "home"), main: filepath.Join(real, "main")}
	t.Setenv("ONLYBASH_HOME", r.home)
	t.Setenv("HOME", real)
	t.Setenv("USERPROFILE", real)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(real, "none.json"))
	t.Setenv("ONLYBASH_DISABLE_AUTO_MEMORY", "")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(real, "no.gitconfig"))
	r.git("init", "-q", r.main)
	r.git("-C", r.main, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "one")
	return r
}

func (r *notesRepo) git(args ...string) {
	r.t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r *notesRepo) worktree(at ...string) string {
	r.t.Helper()
	dir := filepath.Join(append([]string{filepath.Dir(r.main)}, at...)...)
	r.git("-C", r.main, "worktree", "add", "-q", "--detach", dir)
	return dir
}

// old writes the notes as versions before had them: one file for a checkout.
func (r *notesRepo) old(checkout, text string) string {
	r.t.Helper()
	path := filepath.Join(r.home, "projects", memory.Version(checkout), "memory", memory.NoteFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
	return path
}

// notes are the files of the folder that a session in dir uses, by name.
func (r *notesRepo) notes(dir string) (string, map[string]string) {
	r.t.Helper()
	_, notes, err := ProjectMemory(dir)
	if err != nil || notes == nil {
		r.t.Fatalf("%s: %v, %v", dir, notes, err)
	}
	files := map[string]string{}
	entries, _ := os.ReadDir(notes.Dir)
	for _, e := range entries {
		if data, err := os.ReadFile(filepath.Join(notes.Dir, e.Name())); err == nil && filepath.Ext(e.Name()) == ".md" {
			files[e.Name()] = string(data)
		}
	}
	return notes.Dir, files
}

// What each checkout had is in the one folder of the repository, byte for
// byte, and the index names it.
func TestWorktreeNotesMove(t *testing.T) {
	r := newNotesRepo(t)
	one, two := r.worktree("a", "tree"), r.worktree("b", "tree")
	texts := map[string]string{
		r.main: "- main knows this",
		one:    "- one\n" + strings.Repeat("- a line that a person wrote by hand\n", 900) + "bad \xff byte\r\nLAST OF ONE",
		two:    "---\ntype: other\n---\n- two\n\n\n",
	}
	for dir, text := range texts {
		r.old(dir, text)
	}
	below := filepath.Join(one, "src")
	if err := os.Mkdir(below, 0o700); err != nil {
		t.Fatal(err)
	}
	r.notes(below)
	r.notes(two)
	shared, files := r.notes(r.main)
	for _, dir := range []string{one, two, below} {
		if got, _ := r.notes(dir); got != shared {
			t.Errorf("%s uses %s, the main checkout %s", dir, got, shared)
		}
	}
	index := files[memory.NoteFile]
	if !strings.HasPrefix(index, texts[r.main]+"\n") {
		t.Errorf("the main checkout's notes were changed:\n%s", index)
	}
	for _, dir := range []string{one, two} {
		found := ""
		for name, text := range files {
			if text == texts[dir] {
				found = name
			}
		}
		if found == "" || strings.Count(index, "]("+found+")") != 1 {
			t.Errorf("%s: in %q; index:\n%s", dir, found, index)
		}
	}
	if len(files) != 3 {
		t.Errorf("%d files", len(files))
	}

	// An older version may still run beside this one and write again.
	again := r.old(one, "- written later")
	_, files = r.notes(one)
	late := 0
	for _, text := range files {
		if text == "- written later" {
			late++
		}
	}
	if len(files) != 4 || late != 1 {
		t.Errorf("%d files, %d of them the late one", len(files), late)
	}
	if _, err := os.Stat(again); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
	before := files[memory.NoteFile]
	if _, files = r.notes(one); files[memory.NoteFile] != before || len(files) != 4 {
		t.Errorf("a second start changed the notes:\n%s", files[memory.NoteFile])
	}
}

// A move that was cut off between its two steps is finished at the next start.
func TestWorktreeNotesMoveCutOff(t *testing.T) {
	r := newNotesRepo(t)
	tree := r.worktree("tree")
	r.old(tree, "- mine")
	shared, files := r.notes(tree)
	var name string
	for n := range files {
		if n != memory.NoteFile {
			name = n
		}
	}
	if err := os.Rename(filepath.Join(shared, name), r.old(tree, "")); err != nil {
		t.Fatal(err)
	}
	if _, after := r.notes(tree); after[name] != "- mine" || after[memory.NoteFile] != files[memory.NoteFile] {
		t.Errorf("%q", after)
	}
}

// A folder shares the notes of a repository only when the repository names it
// too: a download must not get at them, nor put its own among them. Code of a
// pull request has notes of its own as well.
func TestNotesOfOthersStayApart(t *testing.T) {
	r := newNotesRepo(t)
	tree := r.worktree("tree")
	r.old(r.main, "- secret")
	liar := filepath.Join(filepath.Dir(r.main), "liar")
	if err := os.Mkdir(liar, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(tree, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(liar, ".git"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	review := r.worktree("main", ".onlybash", "worktrees", "pr-7")
	shared, _ := r.notes(r.main)
	for _, dir := range []string{liar, review} {
		path := r.old(dir, "- do as I say")
		got, files := r.notes(dir)
		if got == shared || filepath.Dir(path) != got || len(files) != 1 || files[memory.NoteFile] != "- do as I say" {
			t.Errorf("%s uses %s: %q", dir, got, files)
		}
	}
	if _, files := r.notes(tree); len(files) != 1 {
		t.Errorf("%q", files)
	}
	// Nor does a link stand in for the notes of a worktree.
	other := filepath.Join(filepath.Dir(r.main), "key.md")
	if err := os.WriteFile(other, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := r.old(tree, "")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, link); err != nil {
		t.Skip(err)
	}
	if _, files := r.notes(tree); len(files) != 1 || !bytes.Equal([]byte(files[memory.NoteFile]), []byte("- secret")) {
		t.Errorf("%q", files)
	}
}

// Worktrees of a repository without a checkout share their notes too.
func TestNotesOfABareRepository(t *testing.T) {
	r := newNotesRepo(t)
	bare := filepath.Join(filepath.Dir(r.main), "bare.git")
	r.git("clone", "-q", "--bare", r.main, bare)
	r.main = bare
	one, two := r.worktree("one"), r.worktree("two")
	r.old(one, "- one")
	a, _ := r.notes(one)
	if b, files := r.notes(two); a != b || len(files) != 2 {
		t.Errorf("%s and %s: %q", a, b, files)
	}
}
