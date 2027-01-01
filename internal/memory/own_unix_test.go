//go:build !windows

package memory

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Where another user may write, a link of the person's own is not followed.
func TestOwnLinkWhereOthersMayWrite(t *testing.T) {
	home, other, root := homeDir(t), realDir(t), realDir(t)
	writeFiles(t, other, map[string]string{"d/a.md": "text"})
	link(t, filepath.Join(other, "d/a.md"), filepath.Join(home, ".claude/CLAUDE.md"))
	const no = ".claude/CLAUDE.md: not loaded: a link to or through a place where another user may write"
	for _, tc := range []struct {
		name string
		mode os.FileMode
		back os.FileMode
		want string
	}{
		{"d/a.md", 0o666, 0o644, no}, {"d", 0o777, 0o755, no}, {"d", 0o777 | os.ModeSticky, 0o755, "User text"}, {"d", 0o755, 0o755, "User text"},
	} {
		at := filepath.Join(other, tc.name)
		if err := os.Chmod(at, tc.mode); err != nil {
			t.Fatal(err)
		}
		check(t, ownLoaded(t, home, root, Imports{}), tc.want)
		if err := os.Chmod(at, tc.back); err != nil {
			t.Fatal(err)
		}
	}
	fifo := filepath.Join(home, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip(err)
	}
	for _, target := range []string{fifo, "/dev/zero"} {
		at := filepath.Join(home, ".claude/CLAUDE.md")
		_ = os.Remove(at)
		link(t, target, at)
		if got := ownLoaded(t, home, root, Imports{}); len(got) != 1 || got[0] != ".claude/CLAUDE.md: not loaded: "+importNotFile {
			t.Errorf("%s: %q", target, got)
		}
	}
	if os.Getuid() == 0 {
		at := filepath.Join(other, "d/a.md")
		if err := os.Chown(at, 12345, 12345); err != nil {
			t.Skip(err)
		}
		_ = os.Remove(filepath.Join(home, ".claude/CLAUDE.md"))
		link(t, at, filepath.Join(home, ".claude/CLAUDE.md"))
		check(t, ownLoaded(t, home, root, Imports{}), no)
	}
}

// A link outside the home folder that leads back into it is still one that
// others may have made.
func TestOwnLinkBackByAPlaceOfOthers(t *testing.T) {
	home, other, root := homeDir(t), realDir(t), realDir(t)
	writeFiles(t, home, map[string]string{"notes/a.md": "text"})
	link(t, home, filepath.Join(other, "open/back"))
	link(t, filepath.Join(other, "open/back/notes/a.md"), filepath.Join(home, ".claude/CLAUDE.md"))
	check(t, ownLoaded(t, home, root, Imports{}), "User text")
	if err := os.Chmod(filepath.Join(other, "open"), 0o777); err != nil {
		t.Fatal(err)
	}
	check(t, ownLoaded(t, home, root, Imports{}), ".claude/CLAUDE.md: not loaded: "+errLinkForeign.Error())
}

// ReadFile leaves out the files of folders above that Load leaves out.
func TestReadFileAboveLikeLoad(t *testing.T) {
	homeDir(t)
	top := realDir(t)
	writeFiles(t, top, map[string]string{"up/CLAUDE.md": "above", "up/.claude/rules/r.md": "rule", "up/p/x": ""})
	p := filepath.Join(top, "up/p")
	file, rule := File{Root: filepath.Join(top, "up"), Name: "CLAUDE.md", Scope: "Project", Above: true}, File{Root: filepath.Join(top, "up"), Name: ".claude/rules/r.md", Scope: "Project", Above: true}
	read := func(f File, im Imports) bool {
		im.Dir = p
		text, own, _ := im.ReadFile(f)
		loaded := Load(t.Context(), []File{f}, im)
		if got := len(loaded) == 1 && loaded[0].Why == ""; got != (text != "") || own {
			t.Errorf("%s: loaded %t, read %q, own %t", f.Name, got, text, own)
		}
		return text != ""
	}
	if !read(file, Imports{}) || read(rule, Imports{}) || !read(rule, Imports{Outside: true}) {
		t.Error("not as it should be")
	}
	if err := os.Chmod(file.Path(), 0o666); err != nil {
		t.Fatal(err)
	}
	if read(file, Imports{}) {
		t.Error("read a file that others may write")
	}
}
