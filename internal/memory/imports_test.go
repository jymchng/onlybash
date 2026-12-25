package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, in, out string // out "" for unchanged
		imports       []string
	}{
		{"anywhere", "See @README.md for all, @package.json too.\n- git @docs/git.md\n@~/.claude/x.md", "", []string{"README.md", "package.json", "docs/git.md", "~/.claude/x.md"}},
		{"spaces", `- @Design\ Docs/api.md and @Design Docs/b.md`, "", []string{"Design Docs/api.md", "Design"}},
		{"not a path", `me@example.com "@a.md" @"b.md" \@c.md`, "", nil},
		{"code spans", "`@a.md` ``x ` @b.md`` @c.md `open @d.md\n\n` @e.md", "", []string{"c.md", "d.md", "e.md"}},
		{"span over lines", "`one\n@a.md` @b.md", "", []string{"b.md"}},
		{"fences", "```\n@a.md\n~~~\n```\n@b.md\n- ~~~~sh\n  @c.md\n  ~~~\n  @d.md\n  ~~~~\n@e.md\n```\n@f.md", "", []string{"b.md", "e.md"}},
		{"comments", "a\n<!-- x\n@a.md\n-->\nb\n  <!-- y --> @b.md\n<!-- open\n@c.md", "a\nb\n @b.md\n<!-- open\n@c.md", []string{"b.md", "c.md"}},
		{"kept comments", "```html\n<!-- a -->\n```\ntext <!-- b -->\n    <!-- c -->\n", "", nil},
	} {
		out, imports := parse(c.in, false)
		if c.out == "" {
			c.out = c.in
		}
		if out != c.out || !reflect.DeepEqual(imports, c.imports) {
			t.Errorf("%s: %q, %q", c.name, out, imports)
		}
	}
	if out, _ := parse("a\n<!-- cut off", true); out != "a\n" {
		t.Errorf("a comment cut by the size limit: %q", out)
	}
}

func put(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// loadedIn lists what Load gives for dir's AGENTS.md and CLAUDE.md after the
// home folder's CLAUDE.md: "name" or "name: why not".
func loadedIn(t *testing.T, dir, home string, im Imports) []string {
	t.Helper()
	if im.Dir == "" {
		im.Dir = dir
	}
	var got []string
	for _, l := range Load(t.Context(), []File{{Root: home, Name: "CLAUDE.md", Scope: "User"}, {Root: dir, Name: "AGENTS.md", Scope: "Project"}, {Root: dir, Name: "CLAUDE.md", Scope: "Project"}}, im) {
		s := filepath.Base(l.File.Path())
		if l.Why != "" {
			s += ": " + l.Why
		}
		got = append(got, s)
	}
	return got
}

func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func homeDir(t *testing.T) string {
	t.Helper()
	home := realDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func check(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestLoadImports(t *testing.T) {
	home := homeDir(t)
	dir := realDir(t)
	put(t, dir, map[string]string{
		"AGENTS.md":     "agents",
		"CLAUDE.md":     "@AGENTS.md @docs/a.md, @docs/gone.md @someone @docs @logo.png @" + filepath.ToSlash(dir) + "/abs.md",
		"docs/a.md":     "@b.md. @../CLAUDE.md", // from its own folder; a loop
		"docs/b.md":     "@a.md @three.md",
		"docs/three.md": "@four.md",
		"docs/four.md":  "@five.md",
		"docs/five.md":  "five",
		"logo.png":      "\x89PNG\r\n\x1a\n\x00\x00",
		"abs.md":        "abs",
	})
	check(t, loadedIn(t, dir, home, Imports{}),
		"AGENTS.md", "CLAUDE.md", "a.md", "b.md", "three.md", "four.md", "five.md: "+importTooDeep,
		"gone.md: missing", "docs: "+importNotFile, "logo.png: "+importNotText, "abs.md")
}

func TestImportsFromOutside(t *testing.T) {
	home := homeDir(t)
	dir, other := realDir(t), realDir(t)
	put(t, home, map[string]string{"mine.md": "mine", "own.md": "own"})
	put(t, other, map[string]string{"secret.md": "secret"})
	put(t, dir, map[string]string{"CLAUDE.md": "@~/mine.md @link.md @in.md", "in.md": "in"})
	if err := os.Symlink(filepath.Join(other, "secret.md"), filepath.Join(dir, "link.md")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("no links here")
		}
		t.Fatal(err)
	}
	check(t, loadedIn(t, dir, home, Imports{}), "CLAUDE.md", "mine.md: "+ImportOutside, "secret.md: "+ImportOutside, "in.md")
	check(t, loadedIn(t, dir, home, Imports{Declined: true}), "CLAUDE.md", "mine.md: "+ImportDeclined, "secret.md: "+ImportDeclined, "in.md")
	check(t, loadedIn(t, dir, home, Imports{Outside: true}), "CLAUDE.md", "mine.md", "secret.md", "in.md")

	// A refusal holds for the path and for where it leads, agreed or not.
	refuse := func(p string) string {
		if p == filepath.Join(other, "secret.md") || p == filepath.Join(home, "mine.md") {
			return "refused"
		}
		return ""
	}
	check(t, loadedIn(t, dir, home, Imports{Outside: true, Refuse: refuse}), "CLAUDE.md", "mine.md: refused", "secret.md: refused", "in.md")

	// The person's own files import from anywhere, but what a project's
	// file names stays the project's word.
	put(t, home, map[string]string{"CLAUDE.md": "@own.md @" + filepath.ToSlash(dir) + "/CLAUDE.md"})
	check(t, loadedIn(t, dir, home, Imports{}), "CLAUDE.md", "own.md", "CLAUDE.md", "mine.md: "+ImportOutside, "secret.md: "+ImportOutside, "in.md")
	put(t, dir, map[string]string{"p.md": "@~/mine.md", "CLAUDE.md": ""})
	put(t, home, map[string]string{"CLAUDE.md": "@" + filepath.ToSlash(dir) + "/p.md"})
	check(t, loadedIn(t, dir, home, Imports{}), "CLAUDE.md", "p.md", "mine.md: "+ImportOutside)
}

func TestImportsAreBounded(t *testing.T) {
	home := homeDir(t)
	dir := realDir(t)
	files := map[string]string{}
	var b strings.Builder
	for i := range importFiles + 5 {
		name := fmt.Sprintf("f%d.md", i)
		files[name] = "x"
		b.WriteString("@" + name + "\n")
	}
	files["CLAUDE.md"] = b.String()
	put(t, dir, files)
	got := loadedIn(t, dir, home, Imports{})
	if n := len(got); n != importFiles+6 || got[n-1] != fmt.Sprintf("f%d.md: %s", importFiles+4, importTooMany) || got[importFiles] != fmt.Sprintf("f%d.md", importFiles-1) {
		t.Errorf("%d: %q", len(got), got[len(got)-7:])
	}
}
