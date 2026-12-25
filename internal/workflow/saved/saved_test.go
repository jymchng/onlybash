package saved

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, dir, file, name, more string) string {
	t.Helper()
	p := filepath.Join(dir, "workflows", file)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("export const meta = {name: '"+name+"', description: 'd'}\n"+more), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiscover(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	own := filepath.Join(home, ".claude")
	sub := filepath.Join(repo, "sub [x]")
	write(t, own, "a.js", "a", "")
	write(t, own, "mine.js", "mine", "")
	write(t, filepath.Join(repo, ".claude"), "a.js", "a", "// top")
	near := write(t, filepath.Join(sub, ".claude"), "a.js", "a", "// near")
	write(t, filepath.Join(repo, ".onlybash"), "b.js", "b", "")
	if err := os.WriteFile(filepath.Join(repo, ".claude", "workflows", "bad.js"), []byte("let x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, problems := Discover([]string{own, "relative"}, []string{sub, repo, home}) // a repository around the home folder
	if len(got) != 3 || len(problems) != 1 || !strings.Contains(problems[0].Error(), "bad.js") {
		t.Fatalf("%+v %v", got, problems)
	}
	if a, _ := Find(got, "/a"); a.File != near || a.Project != home || !strings.Contains(a.Source, "near") {
		t.Errorf("not the nearest: %+v", a)
	}
	if m, _ := Find(got, "mine"); m.Project != "" {
		t.Errorf("the person's own file counts as the repository's: %+v", m)
	}
}

func TestApprovals(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	w, err := Parse("export const meta = {name: 'a', description: 'd'}\nreturn 1")
	if err != nil {
		t.Fatal(err)
	}
	if w.Approve("/p") == nil {
		t.Error("a script without a file was approved for good")
	}
	w.File, w.Project = "/p/.claude/workflows/a.js", "/p"
	if w.Approved("/p") {
		t.Fatal("approved from the start")
	}
	if err := w.Approve("/p"); err != nil || !w.Approved("/p") {
		t.Fatal(err)
	}
	other := w
	other.Source += " "
	if other.Approved("/p") {
		t.Error("another content is approved")
	}
	own := w
	own.Project = ""
	if own.Approved("/p") {
		t.Error("the answer about a repository's file counts for the person's own")
	}
	if err := own.Approve("/p"); err != nil || !own.Approved("/p") || own.Approved("/q") {
		t.Error("the person's own file:", err)
	}
	own.Source += " "
	if !own.Approved("/p") {
		t.Error("the person's own file asks again after a change")
	}
	if AutoAllowed() || AllowAuto() != nil || !AutoAllowed() {
		t.Error("auto mode")
	}
}

func TestSaveFollowsNoLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights there")
	}
	for _, c := range []struct {
		link    string
		project bool
		ok      bool
	}{{".claude", true, false}, {".claude/workflows", true, false}, {".claude/workflows/w.js", true, false},
		{".claude/workflows/w.js", false, false}, {".claude", false, true}, {".claude/workflows", false, true}} {
		dir, elsewhere := t.TempDir(), t.TempDir()
		link := filepath.Join(dir, c.link)
		target := elsewhere
		if strings.HasSuffix(link, ".js") {
			target = filepath.Join(elsewhere, "x")
		}
		if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		err := Save(filepath.Join(dir, ".claude", "workflows", "w.js"), "x", c.project, true)
		if (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
		if left, _ := os.ReadDir(elsewhere); !c.ok && len(left) != 0 {
			t.Errorf("%+v: written through the link", c)
		}
	}
}

func TestProjectFolder(t *testing.T) {
	top := t.TempDir()
	mid, low := filepath.Join(top, "a"), filepath.Join(top, "a", "b")
	folders := []string{low, mid, top}
	if got := ProjectFolder(folders); got != filepath.Join(top, ".claude", "workflows") {
		t.Error(got)
	}
	want := filepath.Join(mid, ".claude", "workflows")
	if err := os.MkdirAll(want, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := ProjectFolder(folders); got != want {
		t.Error(got)
	}
}

func TestOfPlugin(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	root := t.TempDir()
	write(t, root, "release.js", "audit", "")
	write(t, root, "same.js", "audit", "")
	if err := os.WriteFile(filepath.Join(root, "workflows", "bad.js"), []byte("let x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, problems := OfPlugin("acme", root, []string{"workflows/bad.js", "workflows/release.js", "workflows/same.js"})
	if len(got) != 1 || len(problems) != 1 || got[0].Name != "acme:audit" || got[0].FileName() != "audit.js" || !strings.HasSuffix(got[0].File, "release.js") {
		t.Fatalf("%+v %v", got, problems)
	}
	w := DeepResearch()
	if w.Approved("/p") || w.Approve("/p") != nil || !w.Approved("/p") || w.Approved("/q") {
		t.Error("the answer about a bundled one does not last for its project only")
	}
}
